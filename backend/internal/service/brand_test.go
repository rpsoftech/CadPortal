package service

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

// Another API instance changes the icon while this one still remembers the old brand: what goes out must
// carry the version of what it shows, or browsers would keep the wrong picture for good.
func TestBrandImageCarriesTheVersionOfWhatItShows(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	picture := func(c color.Color) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, 192, 192))
		for i := range 192 * 192 {
			img.Set(i%192, i/192, c)
		}
		var b bytes.Buffer
		png.Encode(&b, img) //nolint:errcheck
		return b.Bytes()
	}
	if _, err := s.SetBrandImage(ctx, BrandIcon, picture(color.NRGBA{200, 0, 0, 255}), 0); err != nil {
		t.Fatal(err)
	}
	red, redVersion, err := s.BrandImage(ctx, "icon-32")
	if err != nil {
		t.Fatal(err)
	}
	again, _, _ := s.BrandImage(ctx, "icon-32")
	if &again[0] != &red[0] {
		t.Error("the icon was drawn again for the same version")
	}

	other := &Service{Pool: s.Pool, Q: s.Q}
	if _, err := other.SetBrandImage(ctx, BrandIcon, picture(color.NRGBA{0, 0, 200, 255}), 0); err != nil {
		t.Fatal(err)
	}
	s.brandImages.byName = nil // as after a restart, with the brand itself still remembered
	blue, blueVersion, err := s.BrandImage(ctx, "icon-32")
	if err != nil || blueVersion == redVersion || bytes.Equal(blue, red) {
		t.Errorf("new icon under version %s (old %s), %v", blueVersion, redVersion, err)
	}
	if b, _ := other.Brand(ctx); b.iconVersion() != blueVersion || !strings.HasSuffix(blueVersion, "-37474f") {
		t.Errorf("version %s, want %s", blueVersion, b.iconVersion())
	}
}
