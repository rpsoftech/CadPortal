package service

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
)

// Modules can be turned off on the Settings screen (Keyur, Dec 26: a module shows only where it is
// on, so the portal can be shared with people who see only what they need). The catalog of designs,
// master data, users, settings, the audit log and backups are the base and always on: every module
// builds on the designs. A module that is off is gone from the menu and its API answers 404.
const (
	ModuleOrders      = "orders"      // production orders, their ZIPs and CSV
	ModuleCosting     = "costing"     // saved costing sheets
	ModuleExhibitions = "exhibitions" // exhibitions, stall orders, customers, design links, WhatsApp sends
	ModuleChatbot     = "chatbot"     // the WhatsApp chat bot: its screens, webhooks and timed messages
)

// Modules lists the modules that can be turned off, with their names on screen.
var Modules = []ModuleInfo{
	{Key: ModuleOrders, Label: "Orders"},
	{Key: ModuleCosting, Label: "Costing sheets"},
	{Key: ModuleExhibitions, Label: "Exhibitions and customers"},
	{Key: ModuleChatbot, Label: "WhatsApp chat bot"},
}

type ModuleInfo struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// The name until Settings gives the firm's own. It names no firm: the portal is sold to several.
const (
	DefaultFirmName = "CAD Portal"
	maxFirmName     = 80
	maxFirmShort    = 30
)

const (
	settingFirmName   = "firm_name"
	settingFirmShort  = "firm_short_name"
	settingModulesOff = "modules_off"
	settingBrandColor = "brand_color"
	settingBrandText  = "brand_text_color"
)

// AppInfo is what every signed-in screen needs: the firm's name and which modules are on.
type AppInfo struct {
	FirmName  string          `json:"firm_name"`
	FirmShort string          `json:"firm_short_name"`
	Modules   map[string]bool `json:"modules"`
}

// appInfoCache keeps the firm name and module switches for a few seconds: the module check runs on
// every API call. Saving settings clears it.
type appInfoCache struct {
	mu   sync.Mutex
	at   time.Time
	info AppInfo
	// brand is read with it: every page asks for it, also before sign-in.
	brand Brand
}

const appInfoTTL = 5 * time.Second

// AppInfo reads the firm's name and the module switches.
func (s *Service) AppInfo(ctx context.Context) (AppInfo, error) {
	info, _, err := s.appState(ctx)
	return info, err
}

// Brand reads the firm's names, colours and pictures.
func (s *Service) Brand(ctx context.Context) (Brand, error) {
	_, b, err := s.appState(ctx)
	return b, err
}

func (s *Service) appState(ctx context.Context) (AppInfo, Brand, error) {
	s.info.mu.Lock()
	defer s.info.mu.Unlock()
	if !s.info.at.IsZero() && time.Since(s.info.at) < appInfoTTL {
		return s.info.info, s.info.brand, nil
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return AppInfo{}, Brand{}, err
	}
	images, err := s.Q.ListBrandImages(ctx)
	if err != nil {
		return AppInfo{}, Brand{}, mapErr(err)
	}
	brand := brandFrom(st, images)
	info := AppInfo{FirmName: brand.FirmName, FirmShort: brand.FirmShort, Modules: map[string]bool{}}
	for _, m := range Modules {
		info.Modules[m.Key] = !slices.Contains(st.modulesOff, m.Key)
	}
	s.info.info, s.info.brand, s.info.at = info, brand, time.Now()
	return info, brand, nil
}

func (s *Service) forgetAppInfo() {
	s.info.mu.Lock()
	s.info.at = time.Time{}
	s.info.mu.Unlock()
}

// ModuleOn says whether a module is on. When the settings cannot be read it says on: a database
// error must not hide screens, and the call that follows fails on its own.
func (s *Service) ModuleOn(ctx context.Context, module string) bool {
	info, err := s.AppInfo(ctx)
	if err != nil {
		return true
	}
	on, known := info.Modules[module]
	return on || !known
}

// FirmName is the firm's full name, printed on job bags, slips and posters.
func (s *Service) FirmName(ctx context.Context) string {
	if info, err := s.AppInfo(ctx); err == nil {
		return info.FirmName
	}
	return DefaultFirmName
}

func parseModulesOff(v string) []string {
	var out []string
	for _, k := range strings.Split(v, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// saveAppSettings stores the firm names and the module switches from a settings change.
func saveAppSettings(ctx context.Context, q *db.Queries, in SettingsInput, by pgtype.Int8) error {
	set := func(key, value string) error {
		if value == "" {
			return q.DeleteSetting(ctx, key)
		}
		return q.UpsertSetting(ctx, db.UpsertSettingParams{Key: key, Value: value, UpdatedBy: by})
	}
	if in.FirmName != nil {
		v := strings.Join(strings.Fields(*in.FirmName), " ")
		if utf8.RuneCountInString(v) > maxFirmName {
			return invalid("the firm name is at most %d characters", maxFirmName)
		}
		if strings.IndexFunc(v, func(r rune) bool { return r > 0xFF }) >= 0 {
			return invalid("the firm name is printed on PDFs, so it takes English letters, digits and signs only")
		}
		if err := set(settingFirmName, v); err != nil {
			return err
		}
	}
	if in.FirmShortName != nil {
		v := strings.Join(strings.Fields(*in.FirmShortName), " ")
		if utf8.RuneCountInString(v) > maxFirmShort {
			return invalid("the short name is at most %d characters", maxFirmShort)
		}
		if err := set(settingFirmShort, v); err != nil {
			return err
		}
	}
	if in.BrandColor != nil || in.BrandTextColor != nil {
		st, err := readSettings(ctx, q)
		if err != nil {
			return err
		}
		if in.BrandColor != nil {
			st.brandColor = strings.ToLower(strings.TrimSpace(*in.BrandColor))
		}
		if in.BrandTextColor != nil {
			st.brandText = strings.ToLower(strings.TrimSpace(*in.BrandTextColor))
		}
		if err := checkBrandColors(st.brandColor, st.brandText); err != nil {
			return err
		}
		if err := set(settingBrandColor, st.brandColor); err != nil {
			return err
		}
		if err := set(settingBrandText, st.brandText); err != nil {
			return err
		}
	}
	if in.Modules != nil {
		var off []string
		for k, on := range in.Modules {
			if !slices.ContainsFunc(Modules, func(m ModuleInfo) bool { return m.Key == k }) {
				return invalid("unknown module %q", k)
			}
			if !on {
				off = append(off, k)
			}
		}
		slices.Sort(off)
		if err := set(settingModulesOff, strings.Join(off, ",")); err != nil {
			return err
		}
	}
	return nil
}
