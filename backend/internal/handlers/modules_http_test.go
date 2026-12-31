package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/internal/auth"
	"github.com/rpsoftech/cad-portal/backend/internal/export"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

func TestModuleSwitchesAndFirmName(t *testing.T) {
	r, svc, _ := newHTTPEnv(t)
	ctx := context.Background()
	admin := token(t, auth.Admin)

	var info service.AppInfo
	w := do(r, "GET", "/api/v1/app-info", admin, "", nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &info) != nil || info.FirmName != service.DefaultFirmName || !info.Modules["orders"] {
		t.Fatalf("app info = %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", "/api/v1/orders", admin, "", nil); w.Code != 200 {
		t.Fatalf("orders while on = %d", w.Code)
	}

	name, short := "Silver Line Exports", "Silver Line"
	if _, err := svc.UpdateSettings(ctx, service.SettingsInput{
		FirmName: &name, FirmShortName: &short, Modules: map[string]bool{"orders": false, "exhibitions": true},
	}, 0); err != nil {
		t.Fatal(err)
	}
	w = do(r, "GET", "/api/v1/app-info", admin, "", nil)
	if json.Unmarshal(w.Body.Bytes(), &info) != nil || info.FirmName != name || info.FirmShort != short || info.Modules["orders"] || !info.Modules["costing"] {
		t.Fatalf("app info after = %s", w.Body)
	}
	for _, p := range []string{"/api/v1/orders", "/api/v1/orders/1", "/api/v1/exports/orders-csv"} {
		if w := do(r, "GET", p, admin, "", nil); w.Code != 404 || !strings.Contains(w.Body.String(), "turned off") {
			t.Errorf("%s while off = %d %s", p, w.Code, w.Body)
		}
	}
	// The base and other modules stay.
	for _, p := range []string{"/api/v1/designs", "/api/v1/exhibitions", "/api/v1/costing-sheets"} {
		if w := do(r, "GET", p, admin, "", nil); w.Code != 200 {
			t.Errorf("%s = %d %s", p, w.Code, w.Body)
		}
	}
	if got := export.FirmName(); got != "SILVER LINE EXPORTS" {
		t.Errorf("PDF firm name = %q", got)
	}

	bad := "सिल्वर लाइन"
	if _, err := svc.UpdateSettings(ctx, service.SettingsInput{FirmName: &bad}, 0); err == nil {
		t.Error("a firm name the PDFs cannot print was saved")
	}
	if _, err := svc.UpdateSettings(ctx, service.SettingsInput{Modules: map[string]bool{"designs": false}}, 0); err == nil {
		t.Error("the base was turned off")
	}
}
