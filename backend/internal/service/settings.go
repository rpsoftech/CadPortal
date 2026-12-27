package service

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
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
	settingOTPTemplate   = "otp_template"
	settingWelcome       = "welcome_template"
	settingContactName   = "contact_name"
	settingContactNums   = "contact_numbers"
	settingSendInterval  = "send_interval_seconds"
	settingStaffOTP      = "staff_otp_required"
	// The shared secret the WhatsApp server sends with each incoming message (stored encrypted).
	settingInboundSecret = "whatsapp_inbound_secret"
	// The WhatsApp chat's default questions (JSON list) and closing line.
	settingChatQuestions = "chat_questions"
	settingChatDone      = "chat_done_template"
	// The auto-reply to a message nobody answered in time (Keyur, Dec 27), outside the exhibition chat.
	settingAutoReplyOn   = "auto_reply_on"
	settingAutoReplyWait = "auto_reply_wait_seconds"
	settingAutoReplyText = "auto_reply_template"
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

	// Message defaults for every exhibition that does not set its own. Empty uses the built-in
	// wording, which BuiltIn shows.
	OTPTemplate         string `json:"otp_template"`
	WelcomeTemplate     string `json:"welcome_template"`
	ContactName         string `json:"contact_name"`
	ContactNumbers      string `json:"contact_numbers"`
	SendIntervalSeconds int    `json:"send_interval_seconds"`
	// StaffOTPRequired: staff must check a new customer's number with a WhatsApp code; off lets
	// them save without it, marked as not checked.
	StaffOTPRequired bool `json:"staff_otp_required"`
	// Incoming WhatsApp messages: whether a secret is set (never the secret), its last 4 characters,
	// and the WhatsApp chat's default questions and closing line (empty uses BuiltInChat).
	InboundSecretSet  bool        `json:"inbound_secret_set"`
	InboundSecretLast string      `json:"inbound_secret_last4"`
	Chat              ChatWording `json:"chat"`
	BuiltInChat       ChatWording `json:"built_in_chat"`
	// The auto-reply: on or off, how long to wait for a person to answer, and its wording (empty uses
	// BuiltInAutoReply).
	AutoReplyOn          bool              `json:"auto_reply_on"`
	AutoReplyWaitSeconds int               `json:"auto_reply_wait_seconds"`
	AutoReplyTemplate    string            `json:"auto_reply_template"`
	BuiltInAutoReply     string            `json:"built_in_auto_reply"`
	BuiltIn              MessageTemplates  `json:"built_in"`
	Placeholders         []PlaceholderHelp `json:"placeholders"`
}

// SettingsInput changes settings. A nil field is left as it is; an empty string clears it.
type SettingsInput struct {
	WhatsAppURL   *string `json:"whatsapp_api_url"`
	WhatsAppToken *string `json:"whatsapp_api_token"`
	PublicBaseURL *string `json:"public_base_url"`

	OTPTemplate          *string      `json:"otp_template"`
	WelcomeTemplate      *string      `json:"welcome_template"`
	ContactName          *string      `json:"contact_name"`
	ContactNumbers       *string      `json:"contact_numbers"`
	SendIntervalSeconds  *int         `json:"send_interval_seconds"`
	StaffOTPRequired     *bool        `json:"staff_otp_required"`
	InboundSecret        *string      `json:"inbound_secret"`
	Chat                 *ChatWording `json:"chat"`
	AutoReplyOn          *bool        `json:"auto_reply_on"`
	AutoReplyWaitSeconds *int         `json:"auto_reply_wait_seconds"`
	AutoReplyTemplate    *string      `json:"auto_reply_template"`
}

type settings struct {
	waURL, waToken, baseURL                       string
	otpTemplate, welcome, contactName, contactNum string
	sendInterval                                  int // seconds; 0 means the default
	staffOTP                                      bool
	inboundSecret                                 string
	chat                                          ChatWording
	autoReplyOn                                   bool
	autoReplyWait                                 int // seconds; 0 means the default
	autoReplyText                                 string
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
		case settingOTPTemplate:
			st.otpTemplate = r.Value
		case settingWelcome:
			st.welcome = r.Value
		case settingContactName:
			st.contactName = r.Value
		case settingContactNums:
			st.contactNum = r.Value
		case settingSendInterval:
			fmt.Sscan(r.Value, &st.sendInterval)
		case settingStaffOTP:
			st.staffOTP = r.Value == "true"
		case settingInboundSecret:
			if sec, err := s.openSecret(r.Value); err == nil {
				st.inboundSecret = sec
			}
		case settingChatQuestions:
			st.chat.Questions = parseChatQuestions([]byte(r.Value))
		case settingChatDone:
			st.chat.Done = r.Value
		case settingAutoReplyOn:
			st.autoReplyOn = r.Value == "true"
		case settingAutoReplyWait:
			fmt.Sscan(r.Value, &st.autoReplyWait)
		case settingAutoReplyText:
			st.autoReplyText = r.Value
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
		OTPTemplate: st.otpTemplate, WelcomeTemplate: st.welcome, ContactName: st.contactName,
		ContactNumbers: st.contactNum, SendIntervalSeconds: st.interval(), StaffOTPRequired: st.staffOTP,
		BuiltIn: builtInTemplates, Placeholders: placeholderHelp,
		InboundSecretSet: st.inboundSecret != "", Chat: st.chatView(), BuiltInChat: builtInChat,
		AutoReplyOn: st.autoReplyOn, AutoReplyWaitSeconds: st.autoReplyWaitSeconds(), AutoReplyTemplate: st.autoReplyText,
		BuiltInAutoReply: builtInAutoReply,
	}
	if n := len(st.waToken); n > 0 {
		v.WhatsAppTokenLast = st.waToken[max(0, n-4):]
	}
	if n := len(st.inboundSecret); n > 0 {
		v.InboundSecretLast = st.inboundSecret[max(0, n-4):]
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
			v = whatsapp.BaseURL(v) // the server adds /v1 itself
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
		if in.OTPTemplate != nil {
			v, err := checkTemplate("OTP message", *in.OTPTemplate, 1000, true)
			if err != nil {
				return err
			}
			if err := set(q, settingOTPTemplate, v); err != nil {
				return err
			}
		}
		if in.WelcomeTemplate != nil {
			v, err := checkTemplate("welcome message", *in.WelcomeTemplate, 4000, false)
			if err != nil {
				return err
			}
			if err := set(q, settingWelcome, v); err != nil {
				return err
			}
		}
		if in.ContactName != nil {
			v := strings.TrimSpace(*in.ContactName)
			if len([]rune(v)) > 120 {
				return invalid("the contact card name is at most 120 characters")
			}
			if err := set(q, settingContactName, v); err != nil {
				return err
			}
		}
		if in.ContactNumbers != nil {
			v, err := checkContactNumbers(*in.ContactNumbers)
			if err != nil {
				return err
			}
			if err := set(q, settingContactNums, v); err != nil {
				return err
			}
		}
		if in.SendIntervalSeconds != nil {
			n := *in.SendIntervalSeconds
			if n != 0 && (n < minSendInterval || n > maxSendInterval) {
				return invalid("the pause between messages must be %d to %d seconds", minSendInterval, maxSendInterval)
			}
			v := ""
			if n != 0 {
				v = fmt.Sprint(n)
			}
			if err := set(q, settingSendInterval, v); err != nil {
				return err
			}
		}
		if in.StaffOTPRequired != nil {
			v := ""
			if *in.StaffOTPRequired {
				v = "true"
			}
			if err := set(q, settingStaffOTP, v); err != nil {
				return err
			}
		}
		if in.InboundSecret != nil {
			sec := strings.TrimSpace(*in.InboundSecret)
			if sec != "" && (len(sec) < 16 || len(sec) > 200) {
				return invalid("the incoming-message secret must be 16 to 200 characters")
			}
			sealed := ""
			if sec != "" {
				var err error
				if sealed, err = s.sealSecret(sec); err != nil {
					return err
				}
			}
			if err := set(q, settingInboundSecret, sealed); err != nil {
				return err
			}
		}
		if in.Chat != nil {
			w, err := checkChatWording(*in.Chat)
			if err != nil {
				return err
			}
			qs := ""
			if len(w.Questions) > 0 {
				qs = string(encodeChatQuestions(w.Questions))
			}
			if err := set(q, settingChatQuestions, qs); err != nil {
				return err
			}
			if err := set(q, settingChatDone, w.Done); err != nil {
				return err
			}
		}
		if in.AutoReplyOn != nil {
			v := ""
			if *in.AutoReplyOn {
				v = "true"
			}
			if err := set(q, settingAutoReplyOn, v); err != nil {
				return err
			}
		}
		if in.AutoReplyWaitSeconds != nil {
			n := *in.AutoReplyWaitSeconds
			if n != 0 && (n < minAutoReplyWait || n > maxAutoReplyWait) {
				return invalid("the auto-reply can wait 10 seconds to 24 hours (%d to %d seconds)", minAutoReplyWait, maxAutoReplyWait)
			}
			v := ""
			if n != 0 && n != defaultAutoReplyWait {
				v = fmt.Sprint(n)
			}
			if err := set(q, settingAutoReplyWait, v); err != nil {
				return err
			}
		}
		if in.AutoReplyTemplate != nil {
			v, err := checkTemplate("auto-reply", *in.AutoReplyTemplate, 1000, false)
			if err != nil {
				return err
			}
			if err := set(q, settingAutoReplyText, v); err != nil {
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

// StaffOTPRequired reports whether staff must check a new customer's number with a WhatsApp code.
func (s *Service) StaffOTPRequired(ctx context.Context) bool {
	st, err := s.loadSettings(ctx)
	return err == nil && st.staffOTP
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

// interval is the pause between queued WhatsApp messages.
func (st settings) interval() int {
	if st.sendInterval == 0 {
		return defaultSendInterval
	}
	return st.sendInterval
}

// chatView is the Settings chat wording as saved: an empty list and line mean the built-in wording.
func (st settings) chatView() ChatWording {
	w := st.chat
	if w.Questions == nil {
		w.Questions = []ChatQuestion{}
	}
	return w
}

// The auto-reply's wait: 5 minutes unless changed (Keyur, Dec 27: 60 minutes is too long, and it must
// be changeable).
const (
	defaultAutoReplyWait = 300
	minAutoReplyWait     = 10
	maxAutoReplyWait     = 24 * 60 * 60
)

func (st settings) autoReplyWaitSeconds() int {
	if st.autoReplyWait < minAutoReplyWait || st.autoReplyWait > maxAutoReplyWait {
		return defaultAutoReplyWait
	}
	return st.autoReplyWait
}
