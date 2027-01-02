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
	"slices"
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
	settingWhatsAppVer   = "whatsapp_api_version"
	settingPublicBaseURL = "public_base_url"
	settingOTPTemplate   = "otp_template"
	settingWelcome       = "welcome_template"
	settingContactName   = "contact_name"
	settingContactNums   = "contact_numbers"
	settingSendInterval  = "send_interval_seconds"
	settingStaffOTP      = "staff_otp_required"
)

// SettingsView is what the Settings screen shows. The token itself is never in it.
type SettingsView struct {
	WhatsAppURL       string `json:"whatsapp_api_url"`
	WhatsAppTokenSet  bool   `json:"whatsapp_token_set"`
	WhatsAppTokenLast string `json:"whatsapp_token_last4"`
	// WhatsAppVersion is the server API version sends use: v1 (true or false per number) or v2 (the
	// message id per number, which the chat bot's read follow-ups need).
	WhatsAppVersion string `json:"whatsapp_api_version"`
	PublicBaseURL   string `json:"public_base_url"`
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
	StaffOTPRequired bool              `json:"staff_otp_required"`
	BuiltIn          MessageTemplates  `json:"built_in"`
	Placeholders     []PlaceholderHelp `json:"placeholders"`

	// The firm's names as saved (empty uses the defaults) and which modules are on.
	FirmName      string          `json:"firm_name"`
	FirmShortName string          `json:"firm_short_name"`
	Modules       map[string]bool `json:"modules"`
	ModuleList    []ModuleInfo    `json:"module_list"`

	// The brand as it applies, with its colours and pictures.
	Brand Brand `json:"brand"`
	// The letters in front of new order numbers as they apply; empty means the number alone.
	OrderPrefix           string `json:"order_prefix"`
	ExhibitionOrderPrefix string `json:"exhibition_order_prefix"`
}

// SettingsInput changes settings. A nil field is left as it is; an empty string clears it.
type SettingsInput struct {
	WhatsAppURL     *string `json:"whatsapp_api_url"`
	WhatsAppToken   *string `json:"whatsapp_api_token"`
	WhatsAppVersion *string `json:"whatsapp_api_version"`
	PublicBaseURL   *string `json:"public_base_url"`

	OTPTemplate         *string `json:"otp_template"`
	WelcomeTemplate     *string `json:"welcome_template"`
	ContactName         *string `json:"contact_name"`
	ContactNumbers      *string `json:"contact_numbers"`
	SendIntervalSeconds *int    `json:"send_interval_seconds"`
	StaffOTPRequired    *bool   `json:"staff_otp_required"`

	FirmName      *string `json:"firm_name"`
	FirmShortName *string `json:"firm_short_name"`
	// Modules turns modules on (true) or off (false); a module left out keeps its switch.
	Modules map[string]bool `json:"modules"`

	// Colours like #37474f; empty goes back to the neutral ones.
	BrandColor     *string `json:"brand_color"`
	BrandTextColor *string `json:"brand_text_color"`
	// Unlike the others, an empty order prefix is a choice of its own: numbers without letters.
	OrderPrefix           *string `json:"order_prefix"`
	ExhibitionOrderPrefix *string `json:"exhibition_order_prefix"`
}

type settings struct {
	waURL, waToken, waVersion, baseURL            string
	otpTemplate, welcome, contactName, contactNum string
	sendInterval                                  int // seconds; 0 means the default
	staffOTP                                      bool
	firmName, firmShort                           string
	modulesOff                                    []string
	brandColor, brandText                         string
	orderPrefix, exOrderPrefix                    string
}

// version is the WhatsApp server API version sends use; v1 until an admin picks v2.
func (st settings) version() string {
	if v, ok := whatsapp.CheckVersion(st.waVersion); ok {
		return v
	}
	return "v1"
}

func (s *Service) loadSettings(ctx context.Context) (settings, error) {
	st, err := readSettings(ctx, s.Q)
	if err != nil {
		return settings{}, err
	}
	if st.waToken != "" {
		// A token that cannot be opened (the server's key changed) counts as none.
		st.waToken, _ = s.openSecret(st.waToken)
	}
	return st, nil
}

// readSettings reads the settings as stored: the WhatsApp token is still sealed.
func readSettings(ctx context.Context, q *db.Queries) (settings, error) {
	rows, err := q.ListSettings(ctx)
	if err != nil {
		return settings{}, mapErr(err)
	}
	st := settings{orderPrefix: DefaultOrderPrefix, exOrderPrefix: DefaultExhibitionOrderPrefix}
	for _, r := range rows {
		switch r.Key {
		case settingWhatsAppURL:
			st.waURL = r.Value
		case settingWhatsAppToken:
			st.waToken = r.Value
		case settingWhatsAppVer:
			st.waVersion = r.Value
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
		case settingFirmName:
			st.firmName = r.Value
		case settingFirmShort:
			st.firmShort = r.Value
		case settingModulesOff:
			st.modulesOff = parseModulesOff(r.Value)
		case settingBrandColor:
			st.brandColor = r.Value
		case settingBrandText:
			st.brandText = r.Value
		case settingOrderPrefix:
			st.orderPrefix = r.Value
		case settingExhibitionOrderPrefix:
			st.exOrderPrefix = r.Value
		}
	}
	return st, nil
}

func (s *Service) GetSettings(ctx context.Context) (SettingsView, error) {
	st, err := s.loadSettings(ctx)
	if err != nil {
		return SettingsView{}, err
	}
	images, err := s.Q.ListBrandImages(ctx)
	if err != nil {
		return SettingsView{}, mapErr(err)
	}
	v := SettingsView{
		WhatsAppURL: st.waURL, WhatsAppTokenSet: st.waToken != "", WhatsAppVersion: st.version(), PublicBaseURL: st.baseURL,
		EnvWhatsApp: s.WhatsApp != nil, EnvPublicBaseURL: s.AppBaseURL,
		OTPTemplate: st.otpTemplate, WelcomeTemplate: st.welcome, ContactName: st.contactName,
		ContactNumbers: st.contactNum, SendIntervalSeconds: st.interval(), StaffOTPRequired: st.staffOTP,
		BuiltIn: builtInTemplates, Placeholders: placeholderHelp,
		FirmName: st.firmName, FirmShortName: st.firmShort, Modules: map[string]bool{}, ModuleList: Modules,
		Brand: brandFrom(st, images), OrderPrefix: st.orderPrefix, ExhibitionOrderPrefix: st.exOrderPrefix,
	}
	for _, m := range Modules {
		v.Modules[m.Key] = !slices.Contains(st.modulesOff, m.Key)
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
		if in.WhatsAppVersion != nil {
			v, ok := whatsapp.CheckVersion(*in.WhatsAppVersion)
			if !ok {
				return invalid("the WhatsApp API version is v1 or v2")
			}
			if err := set(q, settingWhatsAppVer, v); err != nil {
				return err
			}
		}
		if in.WhatsAppURL != nil {
			v, err := checkHTTPSURL("WhatsApp server address", *in.WhatsAppURL)
			if err != nil {
				return err
			}
			// An address typed with /v2 at its end picks version 2, unless a version is given as well.
			if in.WhatsAppVersion == nil && strings.HasSuffix(strings.ToLower(v), "/v2") {
				if err := set(q, settingWhatsAppVer, "v2"); err != nil {
					return err
				}
			}
			v = whatsapp.BaseURL(v) // the portal adds the version itself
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
		if err := saveAppSettings(ctx, q, in, by); err != nil {
			return err
		}
		if err := saveOrderPrefixes(ctx, q, in, by); err != nil {
			return err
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
	s.forgetAppInfo()
	if err != nil {
		return SettingsView{}, err
	}
	return s.GetSettings(ctx)
}

// whatsApp is the sender to use now: the Settings screen's server and token when both are set,
// otherwise the one from the environment (nil means sending is off).
func (s *Service) whatsApp(ctx context.Context) WhatsAppSender {
	st, err := s.loadSettings(ctx)
	if err == nil && st.waURL != "" && st.waToken != "" {
		if c := whatsapp.New(st.waURL, st.waToken); c != nil {
			return c.WithVersion(st.version())
		}
	}
	if s.WhatsApp == nil {
		return nil
	}
	// The address and token from the environment take the version set on the Settings screen too.
	if c, ok := s.WhatsApp.(*whatsapp.Client); ok && err == nil {
		return c.WithVersion(st.version())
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
