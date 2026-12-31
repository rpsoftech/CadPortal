package handlers

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/auth"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

func brandPicture(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func putPicture(r *gin.Engine, tok, kind string, data []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "x.png")
	fw.Write(data) //nolint:errcheck
	mw.Close()     //nolint:errcheck
	return do(r, "PUT", "/api/v1/settings/brand/"+kind, tok, mw.FormDataContentType(), body.Bytes())
}

func TestBrand(t *testing.T) {
	r, svc, _ := newHTTPEnv(t)
	admin, _ := userToken(t, svc, "admin@example.com", auth.Admin)
	designer := token(t, auth.Designer)
	read := func() (b service.Brand) {
		t.Helper()
		w := do(r, "GET", "/api/v1/brand", "", "", nil)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &b) != nil {
			t.Fatalf("brand = %d %s", w.Code, w.Body)
		}
		return b
	}
	manifest := func() (m service.WebManifest) {
		t.Helper()
		w := do(r, "GET", "/api/v1/brand/manifest.webmanifest", "", "", nil)
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/manifest+json" || json.Unmarshal(w.Body.Bytes(), &m) != nil {
			t.Fatalf("manifest = %d %v %s", w.Code, w.Header(), w.Body)
		}
		return m
	}

	// Nothing set: a neutral name, no pictures, and icons all the same.
	if b := read(); b.FirmName != "CAD Portal" || b.FirmShort != "CAD Portal" || b.LogoURL+b.MarkURL+b.PaperURL+b.IconURL != "" {
		t.Errorf("fresh install = %+v", b)
	}
	paperLogo := func() []byte { _, logo := svc.PaperBrand(t.Context()); return logo }
	if paperLogo() != nil {
		t.Error("PDFs have a logo nobody set")
	}
	before := manifest()
	if before.Display != "standalone" || before.StartURL != "/" || before.ID != "/" || len(before.Icons) != 3 {
		t.Fatalf("manifest = %+v", before)
	}
	// What a phone needs to install the app, and each icon really has the size it claims.
	for i, want := range []struct {
		sizes, purpose string
		side           int
	}{{"192x192", "any", 192}, {"512x512", "any", 512}, {"512x512", "maskable", 512}} {
		icon := before.Icons[i]
		cfg, err := png.DecodeConfig(do(r, "GET", icon.Src, "", "", nil).Body)
		if icon.Sizes != want.sizes || icon.Purpose != want.purpose || icon.Type != "image/png" || err != nil || cfg.Width != want.side || cfg.Height != want.side {
			t.Errorf("icon %d = %+v, picture %d x %d, %v", i, icon, cfg.Width, cfg.Height, err)
		}
	}
	for _, p := range []string{before.Icons[0].Src, before.Icons[1].Src, before.Icons[2].Src, "/api/v1/brand/images/icon-32.png", "/api/v1/brand/images/icon-180.png"} {
		w := do(r, "GET", p, "", "", nil)
		if _, err := png.Decode(w.Body); w.Code != 200 || err != nil {
			t.Errorf("%s = %d %v", p, w.Code, err)
		}
		if long := strings.Contains(w.Header().Get("Cache-Control"), "immutable"); long != strings.Contains(p, "?v=") {
			t.Errorf("%s: Cache-Control %q", p, w.Header().Get("Cache-Control"))
		}
	}
	for _, p := range []string{"logo.png", "nothing.png", "icon-32"} {
		if w := do(r, "GET", "/api/v1/brand/images/"+p, "", "", nil); w.Code != 404 {
			t.Errorf("%s = %d", p, w.Code)
		}
	}

	// Another firm.
	save := func(body map[string]any) (int, string) {
		w := do(r, "PUT", "/api/v1/settings", admin, "application/json", jsonBody(body))
		return w.Code, w.Body.String()
	}
	if c, out := save(map[string]any{"firm_name": "Silver Line Exports", "brand_color": "#003366", "brand_text_color": "#FFEE99"}); c != 200 {
		t.Fatalf("save: %d %s", c, out)
	}
	for name, body := range map[string]map[string]any{
		"unreadable": {"brand_text_color": "#113355"}, "not a colour": {"brand_color": "red"},
		"css": {"brand_color": "#fff;}"},
	} {
		if c, _ := save(body); c != 400 {
			t.Errorf("%s: %d", name, c)
		}
	}
	red := color.NRGBA{200, 0, 0, 255}
	for _, k := range []string{"paper", "logo", "mark", "icon"} {
		if w := putPicture(r, designer, k, brandPicture(t, 900, 900, red)); w.Code != 403 {
			t.Errorf("designer sets %s: %d", k, w.Code)
		}
		if w := putPicture(r, admin, k, brandPicture(t, 900, 900, red)); w.Code != 200 {
			t.Fatalf("set %s: %d %s", k, w.Code, w.Body)
		}
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"icon not square":     putPicture(r, admin, "icon", brandPicture(t, 300, 200, red)),
		"icon off by a pixel": putPicture(r, admin, "icon", brandPicture(t, 2000, 1999, red)),
		"icon too small":      putPicture(r, admin, "icon", brandPicture(t, 100, 100, red)),
		"not a picture":       putPicture(r, admin, "logo", []byte("<svg onload=alert(1)>")),
		"no file":             do(r, "PUT", "/api/v1/settings/brand/logo", admin, "application/json", []byte("{}")),
	} {
		if w.Code != 400 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if w := putPicture(r, admin, "banner", brandPicture(t, 10, 10, red)); w.Code != 404 {
		t.Errorf("unknown kind: %d", w.Code)
	}
	b := read()
	if b.FirmName != "Silver Line Exports" || b.FirmShort != "Silver Line Exports" || b.Color != "#003366" || b.TextColor != "#ffee99" {
		t.Errorf("brand = %+v", b)
	}
	w := do(r, "GET", b.LogoURL, "", "", nil)
	if cfg, err := png.DecodeConfig(w.Body); err != nil || cfg.Width != 640 || cfg.Height != 640 {
		t.Errorf("logo = %+v, %v", cfg, err)
	}
	after := manifest()
	if after.Name != "Silver Line Exports" || after.ThemeColor != "#003366" || after.Icons[0].Src == before.Icons[0].Src {
		t.Errorf("manifest = %+v", after)
	}
	// The maskable icon keeps room around the picture, in the brand colour.
	w = do(r, "GET", after.Icons[2].Src, "", "", nil)
	img, err := png.Decode(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBAModel.Convert(img.At(5, 5)); got != (color.NRGBA{0, 0x33, 0x66, 255}) {
		t.Errorf("corner = %v", got)
	}
	if got := color.NRGBAModel.Convert(img.At(256, 256)); got != red {
		t.Errorf("middle = %v", got)
	}

	// PDFs draw the logo, and none once it is removed.
	if name, logo := svc.PaperBrand(t.Context()); len(logo) == 0 || name != "Silver Line Exports" {
		t.Errorf("PDF brand: %d bytes, %q", len(logo), name)
	}
	if w := do(r, "DELETE", "/api/v1/settings/brand/paper", designer, "", nil); w.Code != 403 {
		t.Errorf("designer removes a picture: %d", w.Code)
	}
	if w := do(r, "DELETE", "/api/v1/settings/brand/paper", admin, "", nil); w.Code != 200 || paperLogo() != nil {
		t.Errorf("remove: %d %s", w.Code, w.Body)
	}
	if c, _ := save(map[string]any{"brand_color": "", "brand_text_color": ""}); c != 200 || read().Color != service.DefaultBrandColor {
		t.Errorf("back to the neutral colours: %d %+v", c, read())
	}
	audit, _ := fetchAudit(t, r, admin, "?action=settings.brand")
	if findAction(audit, "settings.brand_image") == nil || findAction(audit, "settings.brand_image_remove") == nil {
		t.Error("the picture changes are not in the audit log")
	}
}

func TestBrandImageNotModified(t *testing.T) {
	r, _, _ := newHTTPEnv(t)
	const path = "/api/v1/brand/images/icon-32.png"
	etag := do(r, "GET", path, "", "", nil).Header().Get("ETag")
	for header, want := range map[string]int{
		etag: 304, "W/" + etag: 304, `"old", W/` + etag: 304, "*": 304, `"old"`: 200, "": 200, strings.Trim(etag, `"`): 200,
	} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("If-None-Match", header)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("ETag") != etag {
			t.Errorf("If-None-Match %s = %d, ETag %s", header, w.Code, w.Header().Get("ETag"))
		}
	}
}
