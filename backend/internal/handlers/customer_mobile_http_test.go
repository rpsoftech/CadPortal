package handlers

import (
	"context"
	"strings"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// Keyur, Dec 26: only the admin corrects a saved customer's mobile number.
func TestOnlyTheAdminChangesACustomersNumber(t *testing.T) {
	r, svc := newAuthEnv(t)
	ctx := context.Background()
	mkUser(t, svc, "admin@example.com", "admin")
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
	for _, who := range []string{"stall@example.com", "dana@example.com"} {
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
}
