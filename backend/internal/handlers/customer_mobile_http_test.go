package handlers

import (
	"context"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// Keyur, Dec 26: only his own login corrects a saved customer's mobile number (CUSTOMER_MOBILE_EDITORS).
func TestOnlyTheNamedAdminChangesACustomersNumber(t *testing.T) {
	r, svc := mobileEnv(t, []string{"admin@example.com"})
	ctx := context.Background()
	mkUser(t, svc, "admin@example.com", "admin")
	mkUser(t, svc, "other@example.com", "admin")
	mkUser(t, svc, "stall@example.com", "reception")
	mkUser(t, svc, "dana@example.com", "designer")
	c, err := svc.AddCustomer(ctx, 0, service.CustomerInput{Name: "Ramesh", Mobile: "987654321 0"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/customers/" + itoa(c.ID) + "/mobile"
	body := func() []byte {
		return jsonBody(map[string]any{"country_code": "91", "mobile": "98765 43211"})
	}
	for _, who := range []string{"stall@example.com", "dana@example.com", "other@example.com"} {
		if w := do(r, "PUT", path, bearer(t, r, who), "application/json", body()); w.Code != 403 {
			t.Errorf("%s changing a number: %d, want 403", who, w.Code)
		}
	}
	w := do(r, "PUT", path, bearer(t, r, "admin@example.com"), "application/json", body())
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"mobile":"9876543211"`) {
		t.Fatalf("admin changing a number: %d %s", w.Code, w.Body)
	}
	if w := do(r, "PUT", path, bearer(t, r, "admin@example.com"), "application/json",
		jsonBody(map[string]any{"country_code": "91", "mobile": "98765 4321"})); w.Code != 400 {
		t.Errorf("a 9-digit Indian number: %d, want 400", w.Code)
	}
	// The stall screens learn whether to offer the button.
	if w := do(r, "GET", "/api/v1/whatsapp/status", bearer(t, r, "admin@example.com"), "", nil); !strings.Contains(w.Body.String(), `"can_change_mobile":true`) {
		t.Errorf("status for the named admin: %s", w.Body)
	}
	if w := do(r, "GET", "/api/v1/whatsapp/status", bearer(t, r, "other@example.com"), "", nil); !strings.Contains(w.Body.String(), `"can_change_mobile":false`) {
		t.Errorf("status for another admin: %s", w.Body)
	}
}

// With nobody named, nobody can change a number, admins included.
func TestNobodyChangesANumberWhenNoneIsNamed(t *testing.T) {
	r, svc := mobileEnv(t, nil)
	mkUser(t, svc, "admin@example.com", "admin")
	c, err := svc.AddCustomer(context.Background(), 0, service.CustomerInput{Name: "Ramesh", Mobile: "9876543210"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if w := do(r, "PUT", "/api/v1/customers/"+itoa(c.ID)+"/mobile", bearer(t, r, "admin@example.com"), "application/json",
		jsonBody(map[string]any{"mobile": "9876543211"})); w.Code != 403 || !strings.Contains(w.Body.String(), "CUSTOMER_MOBILE_EDITORS") {
		t.Errorf("admin with nobody named: %d %s", w.Code, w.Body)
	}
}

func mobileEnv(t *testing.T, editors []string) (*gin.Engine, *service.Service) {
	t.Helper()
	_, svc := newAuthEnv(t)
	r := gin.New()
	(&H{S: svc, JWTSecret: testSecret, Validate: svc.ValidateToken, Session: svc.CheckSession, MobileEditors: editors}).Register(r)
	return r, svc
}
