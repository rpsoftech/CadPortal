package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/internal/whatsapp"
)

func strp(s string) *string { return &s }

func TestSettingsKeepTheTokenSecret(t *testing.T) {
	s := newTestService(t)
	s.SettingsKey = []byte("test-jwt-secret-0123456789abcdef")
	ctx := context.Background()

	v, err := s.GetSettings(ctx)
	if err != nil || v.WhatsAppTokenSet || v.WhatsAppURL != "" {
		t.Fatalf("empty settings = %+v, %v", v, err)
	}
	if s.WhatsAppEnabled(ctx) {
		t.Error("sending on without any settings")
	}
	v, err = s.UpdateSettings(ctx, SettingsInput{
		WhatsAppURL: strp("https://wa.example.com/"), WhatsAppToken: strp("secret-token-9876"),
		PublicBaseURL: strp("https://staging.example.com"),
	}, 0)
	if err != nil || v.WhatsAppURL != "https://wa.example.com" || !v.WhatsAppTokenSet || v.WhatsAppTokenLast != "9876" {
		t.Fatalf("saved = %+v, %v", v, err)
	}
	var stored string
	if err := s.Pool.QueryRow(ctx, "SELECT value FROM app_settings WHERE key = 'whatsapp_api_token'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "secret-token") {
		t.Errorf("token stored in clear: %q", stored)
	}
	if !s.WhatsAppEnabled(ctx) {
		t.Error("sending off with a server and token set")
	}
	e := newExhibition(t, s)
	if e.VisitorURL != "https://staging.example.com/visit/"+e.VisitorToken {
		t.Errorf("visitor url = %q", e.VisitorURL)
	}
	// Leaving the token out keeps it; an empty string clears it.
	if v, _ := s.UpdateSettings(ctx, SettingsInput{WhatsAppURL: strp("https://wa2.example.com")}, 0); !v.WhatsAppTokenSet {
		t.Error("token lost when only the address changed")
	}
	if v, _ := s.UpdateSettings(ctx, SettingsInput{WhatsAppToken: strp("")}, 0); v.WhatsAppTokenSet || s.WhatsAppEnabled(ctx) {
		t.Error("token not cleared")
	}
	if _, err := s.UpdateSettings(ctx, SettingsInput{PublicBaseURL: strp("javascript:alert(1)")}, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad address: %v", err)
	}
	// Without a key a token cannot be stored.
	s.SettingsKey = nil
	if _, err := s.UpdateSettings(ctx, SettingsInput{WhatsAppToken: strp("x")}, 0); err == nil {
		t.Error("token stored without a key")
	}
}

func TestStallDesignsShowGrossOnly(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	cat := firstCategoryID(t, s, "Rings")
	ds, err := s.CreateDesign(ctx, DesignInput{Code: "LR-Stall-1", Name: "Stall", CategoryID: cat, Size: "7"})
	if err != nil {
		t.Fatal(err)
	}
	vol := d("200")
	if _, err := s.CreateVariation(ctx, ds.ID, BaseInput{VolumeMM3: &vol}); err != nil {
		t.Fatal(err)
	}
	out, err := s.StallDesigns(ctx, "lr-stall", 5)
	if err != nil || len(out) != 1 || out[0].Size != "7" || len(out[0].Weights) == 0 || out[0].Weights[0].Metal != "22KY" || out[0].Weights[0].GrossG != "3.550" {
		t.Fatalf("stall designs = %+v, %v", out, err)
	}
}

func TestWhatsAppAPIVersion(t *testing.T) {
	s := newTestService(t)
	s.SettingsKey = []byte("test-jwt-secret-0123456789abcdef")
	ctx := context.Background()
	v, err := s.GetSettings(ctx)
	if err != nil || v.WhatsAppVersion != "v1" {
		t.Fatalf("default = %q, %v", v.WhatsAppVersion, err)
	}
	if _, err := s.UpdateSettings(ctx, SettingsInput{WhatsAppVersion: strp("v3")}, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("v3: %v", err)
	}
	v, err = s.UpdateSettings(ctx, SettingsInput{WhatsAppURL: strp("https://wa.example.com/v2"), WhatsAppToken: strp("tok-1234")}, 0)
	if err != nil || v.WhatsAppVersion != "v2" || v.WhatsAppURL != "https://wa.example.com" {
		t.Fatalf("address with /v2 = %+v, %v", v, err)
	}
	c, ok := s.whatsApp(ctx).(*whatsapp.Client)
	if !ok || c.Version != "v2" {
		t.Fatalf("sender = %#v", s.whatsApp(ctx))
	}
	if v, _ := s.UpdateSettings(ctx, SettingsInput{WhatsAppVersion: strp(" V1 ")}, 0); v.WhatsAppVersion != "v1" {
		t.Errorf("back to v1 = %q", v.WhatsAppVersion)
	}
}
