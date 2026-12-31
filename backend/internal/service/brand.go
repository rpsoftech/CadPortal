package service

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/rpsoftech/cad-portal/backend/internal/db"
	"github.com/rpsoftech/cad-portal/backend/internal/media"
)

// The brand is a setting, so the portal can be sold to any firm: names, two colours and four pictures.
// No firm's name or picture is in the code; until one is set the portal shows a neutral name and no logo.
const (
	BrandPaper = "paper" // beside the firm's name on PDFs
	BrandLogo  = "logo"  // on the sign-in page
	BrandMark  = "mark"  // in the top bar, on the brand colour
	BrandIcon  = "icon"  // square: the installed app and the browser tab

	DefaultBrandColor     = "#37474f"
	DefaultBrandTextColor = "#ffffff"

	// MaxBrandUpload is the largest picture file taken; it is stored smaller (brandMaxSide).
	MaxBrandUpload = 4 << 20
	minBrandIcon   = 192
	minContrast    = 4.5 // WCAG AA, for the top bar's text
)

var brandMaxSide = map[string]int{BrandPaper: 640, BrandLogo: 640, BrandMark: 320, BrandIcon: 512}

//go:embed assets/default_icon.png
var defaultIcon []byte

// brandIcons are the sizes of the app icon by name: the side in pixels, and how much of it the picture fills.
var brandIcons = map[string]struct {
	side  int
	share float64
}{
	"icon-32": {32, 1}, "icon-180": {180, 1}, "icon-192": {192, 1}, "icon-512": {512, 1},
	"icon-maskable-512": {512, 0.8},
}

// Brand is what every page needs, before sign-in too. A picture's address is empty when there is none.
type Brand struct {
	FirmName  string `json:"firm_name"`
	FirmShort string `json:"firm_short_name"`
	Color     string `json:"color"`
	TextColor string `json:"text_color"`
	PaperURL  string `json:"paper_url"`
	LogoURL   string `json:"logo_url"`
	MarkURL   string `json:"mark_url"`
	IconURL   string `json:"icon_url"`

	versions map[string]string // picture kind to version
}

// WebManifest describes the installed app.
type WebManifest struct {
	Name            string            `json:"name"`
	ShortName       string            `json:"short_name"`
	Description     string            `json:"description"`
	ID              string            `json:"id"`
	StartURL        string            `json:"start_url"`
	Scope           string            `json:"scope"`
	Display         string            `json:"display"`
	Orientation     string            `json:"orientation"`
	BackgroundColor string            `json:"background_color"`
	ThemeColor      string            `json:"theme_color"`
	Icons           []WebManifestIcon `json:"icons"`
}

type WebManifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose"`
}

func brandFrom(st settings, images []db.ListBrandImagesRow) Brand {
	b := Brand{
		FirmName: orDefault(st.firmName, DefaultFirmName), Color: orDefault(st.brandColor, DefaultBrandColor),
		TextColor: orDefault(st.brandText, DefaultBrandTextColor), versions: map[string]string{},
	}
	b.FirmShort = orDefault(st.firmShort, b.FirmName)
	for _, i := range images {
		b.versions[i.Kind] = i.Version
	}
	b.PaperURL, b.LogoURL, b.MarkURL, b.IconURL =
		b.url(BrandPaper), b.url(BrandLogo), b.url(BrandMark), b.url(BrandIcon)
	return b
}

func (b Brand) url(kind string) string {
	if b.versions[kind] == "" {
		return ""
	}
	return brandImagePath(kind, b.versions[kind])
}

func brandImagePath(name, version string) string {
	return "/api/v1/brand/images/" + name + ".png?v=" + version
}

// iconVersion changes with the icon and with the colour drawn behind it.
func (b Brand) iconVersion() string { return iconVersion(b.versions[BrandIcon], b.Color) }

func iconVersion(picture, color string) string {
	return orDefault(picture, "default") + "-" + strings.TrimPrefix(color, "#")
}

// Manifest is the installed app's description in this brand.
func (b Brand) Manifest() WebManifest {
	icon := func(name, size, purpose string) WebManifestIcon {
		return WebManifestIcon{Src: brandImagePath(name, b.iconVersion()), Sizes: size, Type: "image/png", Purpose: purpose}
	}
	return WebManifest{
		Name: b.FirmName, ShortName: b.FirmShort, Description: b.FirmName + ": designs, orders and exhibitions.",
		ID: "/", StartURL: "/", Scope: "/", Display: "standalone", Orientation: "any",
		BackgroundColor: b.Color, ThemeColor: b.Color,
		Icons: []WebManifestIcon{
			icon("icon-192", "192x192", "any"), icon("icon-512", "512x512", "any"),
			icon("icon-maskable-512", "512x512", "maskable"),
		},
	}
}

// ImageVersion is the version of a picture by its name without ".png"; false when there is none.
func (b Brand) ImageVersion(name string) (string, bool) {
	if _, ok := brandIcons[name]; ok {
		return b.iconVersion(), true
	}
	v := b.versions[name]
	return v, v != ""
}

// drawnImage is a brand picture or icon as it is sent, with its version.
type drawnImage struct {
	version string
	data    []byte
}

// brandImageCache keeps each picture and icon in its last version: the addresses are public, and drawing
// an icon takes work. There are only a few names, so it stays small.
type brandImageCache struct {
	mu     sync.Mutex
	byName map[string]drawnImage
}

// BrandImage gives one of the four pictures, or an icon drawn from one, with the version of exactly what
// it returns: a picture changed a moment ago never goes out under the old version.
func (s *Service) BrandImage(ctx context.Context, name string) ([]byte, string, error) {
	b, err := s.Brand(ctx)
	if err != nil {
		return nil, "", err
	}
	version, ok := b.ImageVersion(name)
	if !ok {
		return nil, "", ErrNotFound
	}
	c := &s.brandImages
	c.mu.Lock()
	defer c.mu.Unlock() // held while drawing, so a burst of requests draws once
	if kept := c.byName[name]; kept.version == version {
		return kept.data, version, nil
	}

	size, isIcon := brandIcons[name]
	kind := name
	if isIcon {
		kind = BrandIcon
	}
	row, err := s.Q.GetBrandImage(ctx, kind)
	if errors.Is(err, pgx.ErrNoRows) && isIcon {
		row, err = db.GetBrandImageRow{Png: defaultIcon}, nil
	}
	if err != nil {
		return nil, "", mapErr(err)
	}
	out := drawnImage{version: row.Version, data: row.Png}
	if isIcon {
		out.version = iconVersion(row.Version, b.Color)
		if kept := c.byName[name]; kept.version == out.version {
			return kept.data, kept.version, nil
		}
		r, g, bl, _ := parseHexColor(b.Color)
		if out.data, err = media.AppIcon(row.Png, size.side, size.share, color.RGBA{r, g, bl, 255}); err != nil {
			return nil, "", err
		}
	}
	if c.byName == nil {
		c.byName = map[string]drawnImage{}
	}
	c.byName[name] = out
	return out.data, out.version, nil
}

// PaperBrand is what PDFs print: the firm's name and its logo, or nil when there is none. The logo is
// decoration, so a PDF is made without it when it cannot be read.
func (s *Service) PaperBrand(ctx context.Context) (name string, logo []byte) {
	logo, _, _ = s.BrandImage(ctx, BrandPaper)
	return s.FirmName(ctx), logo
}

// SetBrandImage stores one of the four pictures.
func (s *Service) SetBrandImage(ctx context.Context, kind string, data []byte, uid int64) (Brand, error) {
	side, ok := brandMaxSide[kind]
	if !ok {
		return Brand{}, ErrNotFound
	}
	if len(data) == 0 || len(data) > MaxBrandUpload {
		return Brand{}, invalid("the picture must be at most %d MB", MaxBrandUpload>>20)
	}
	out, w, h, err := media.BrandPNG(data, side)
	if err != nil {
		return Brand{}, invalid("%s", err)
	}
	if kind == BrandIcon && (w != h || w < minBrandIcon) {
		return Brand{}, invalid("the app icon must be square, at least %d x %d pixels", minBrandIcon, minBrandIcon)
	}
	sum := sha256.Sum256(out)
	err = s.Q.PutBrandImage(ctx, db.PutBrandImageParams{
		Kind: kind, Png: out, Version: hex.EncodeToString(sum[:6]), UpdatedBy: pgtype.Int8{Int64: uid, Valid: uid > 0},
	})
	s.forgetAppInfo()
	if err != nil {
		return Brand{}, mapErr(err)
	}
	return s.Brand(ctx)
}

// ClearBrandImage removes a picture; removing one that is not there is fine.
func (s *Service) ClearBrandImage(ctx context.Context, kind string) (Brand, error) {
	if brandMaxSide[kind] == 0 {
		return Brand{}, ErrNotFound
	}
	err := s.Q.DeleteBrandImage(ctx, kind)
	s.forgetAppInfo()
	if err != nil {
		return Brand{}, mapErr(err)
	}
	return s.Brand(ctx)
}

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func parseHexColor(v string) (r, g, b uint8, ok bool) {
	if !hexColor.MatchString(v) {
		return 0, 0, 0, false
	}
	n, _ := strconv.ParseUint(v[1:], 16, 32)
	return uint8(n >> 16), uint8(n >> 8), uint8(n), true
}

// contrast is the WCAG contrast ratio of two colours, 1 to 21.
func contrast(a, b string) float64 {
	lum := func(v string) float64 {
		r, g, bl, _ := parseHexColor(v)
		lin := func(c uint8) float64 {
			x := float64(c) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(bl)
	}
	x, y := lum(a), lum(b)
	return (math.Max(x, y) + 0.05) / (math.Min(x, y) + 0.05)
}

// checkBrandColors checks the pair that will apply: the top bar's text must stay readable.
func checkBrandColors(background, text string) error {
	background, text = orDefault(background, DefaultBrandColor), orDefault(text, DefaultBrandTextColor)
	for _, c := range []string{background, text} {
		if !hexColor.MatchString(c) {
			return invalid("a colour is written like #37474f")
		}
	}
	if contrast(background, text) < minContrast {
		return invalid("the text colour cannot be read on the brand colour: pick a lighter or darker one")
	}
	return nil
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
