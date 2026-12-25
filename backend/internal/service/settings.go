package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
)

// Settings an admin changes on the Settings screen. They win over the environment variables
// (WHATSAPP_API_URL, WHATSAPP_API_TOKEN, APP_BASE_URL), which stay the fallback. The WhatsApp token is
// stored encrypted with a key made from the server's JWT secret and never sent back to a browser.

const (
	settingWhatsAppURL   = "whatsapp_api_url"
	settingWhatsAppToken = "whatsapp_api_token"
	settingPublicBaseURL = "public_base_url"
)

// SettingsView is what the Settings screen shows. The token itself is never in it.
type SettingsView struct {
	WhatsAppURL       string `json:"whatsapp_api_url"`
	WhatsAppTokenSet  bool   `json:"whatsapp_token_set"`
	WhatsAppTokenLast string `json:"whatsapp_token_last4"`
	PublicBaseURL     string `json:"public_base_url"`
	// From the environment, shown so the admin knows what applies when a field is empty.
	EnvWhatsApp      bool   `json:"env_whatsapp"`
	EnvPublicBaseURL string `json:"env_public_base_url"`
}

// SettingsInput changes settings. A nil field is left as it is; an empty string clears it.
type SettingsInput struct {
	WhatsAppURL   *string `json:"whatsapp_api_url"`
	WhatsAppToken *string `json:"whatsapp_api_token"`
	PublicBaseURL *string `json:"public_base_url"`
}

type settings struct {
	waURL, waToken, baseURL string
}

func (s *Service) loadSettings(ctx context.Context) (settings, error) {
	rows, err := s.Q.ListSettings(ctx)
	if err != nil {
		return settings{}, mapErr(err)
	}
	var st settings
	for _, r := range rows {
		switch r.Key {
		case settingWhatsAppURL:
			st.waURL = r.Value
		case settingWhatsAppToken:
			if tok, err := s.openSecret(r.Value); err == nil {
				st.waToken = tok
			}
		case settingPublicBaseURL:
			st.baseURL = r.Value
		}
	}
	return st, nil
}

func (s *Service) GetSettings(ctx context.Context) (SettingsView, error) {
	st, err := s.loadSettings(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	v := SettingsView{
		WhatsAppURL: st.waURL, WhatsAppTokenSet: st.waToken != "", PublicBaseURL: st.baseURL,
		EnvWhatsApp: s.WhatsApp != nil, EnvPublicBaseURL: s.AppBaseURL,
	}
	if n := len(st.waToken); n > 0 {
		v.WhatsAppTokenLast = st.waToken[max(0, n-4):]
	}
	return v, nil
}

func checkHTTPSURL(field, raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(raw) > 300 || u.RawQuery != "" || u.Fragment != "" {
		return "", invalid("%s must be a web address like https://example.com", field)
	}
	return raw, nil
}

func (s *Service) UpdateSettings(ctx context.Context, in SettingsInput, uid int64) (SettingsView, error) {
	by := pgtype.Int8{Int64: uid, Valid: uid > 0}
	set := func(q *db.Queries, key, value string) error {
		if value == "" {
			return q.DeleteSetting(ctx, key)
		}
		return q.UpsertSetting(ctx, db.UpsertSettingParams{Key: key, Value: value, UpdatedBy: by})
	}
	err := s.inTx(ctx, func(q *db.Queries) error {
		if in.WhatsAppURL != nil {
			v, err := checkHTTPSURL("WhatsApp server address", *in.WhatsAppURL)
			if err != nil {
				return err
			}
			if err := set(q, settingWhatsAppURL, v); err != nil {
				return err
			}
		}
		if in.PublicBaseURL != nil {
			v, err := checkHTTPSURL("Portal address", *in.PublicBaseURL)
			if err != nil {
				return err
			}
			if err := set(q, settingPublicBaseURL, v); err != nil {
				return err
			}
		}
		if in.WhatsAppToken != nil {
			tok := strings.TrimSpace(*in.WhatsAppToken)
			if len(tok) > 500 {
				return invalid("the WhatsApp token is too long")
			}
			sealed := ""
			if tok != "" {
				var err error
				if sealed, err = s.sealSecret(tok); err != nil {
					return err
				}
			}
			if err := set(q, settingWhatsAppToken, sealed); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return SettingsView{}, err
	}
	return s.GetSettings(ctx)
}

// whatsApp is the sender to use now: the Settings screen's server and token when both are set,
// otherwise the one from the environment (nil means sending is off).
func (s *Service) whatsApp(ctx context.Context) WhatsAppSender {
	if st, err := s.loadSettings(ctx); err == nil && st.waURL != "" && st.waToken != "" {
		if c := whatsapp.New(st.waURL, st.waToken); c != nil {
			return c
		}
	}
	if s.WhatsApp == nil {
		return nil
	}
	return s.WhatsApp
}

// publicBaseURL is the portal's address for visitor QR links: the Settings screen's, else APP_BASE_URL.
func (s *Service) publicBaseURL(ctx context.Context) string {
	if st, err := s.loadSettings(ctx); err == nil && st.baseURL != "" {
		return st.baseURL
	}
	return strings.TrimRight(s.AppBaseURL, "/")
}

var errNoSettingsKey = errors.New("settings encryption key is not set (JWT_SECRET)")

func (s *Service) settingsAEAD() (cipher.AEAD, error) {
	if len(s.SettingsKey) == 0 {
		return nil, errNoSettingsKey
	}
	k := sha256.Sum256(append([]byte("cadportal settings v1\x00"), s.SettingsKey...))
	blk, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blk)
}

func (s *Service) sealSecret(plain string) (string, error) {
	a, err := s.settingsAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return "v1:" + base64.StdEncoding.EncodeToString(a.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (s *Service) openSecret(sealed string) (string, error) {
	a, err := s.settingsAEAD()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, "v1:"))
	if err != nil || len(raw) < a.NonceSize() {
		return "", errors.New("unreadable secret")
	}
	plain, err := a.Open(nil, raw[:a.NonceSize()], raw[a.NonceSize():], nil)
	return string(plain), err
}
