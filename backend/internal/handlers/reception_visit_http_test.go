package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// Reception's flow over HTTP: the exhibition on today, the number lookup with the visit answer, and marking
// the visit. /exhibitions/current must not be read as an exhibition id.
func TestReceptionVisitOverHTTP(t *testing.T) {
	r, svc := newAuthEnv(t)
	ctx := context.Background()
	mkUser(t, svc, "stall@example.com", "reception")
	stall := bearer(t, r, "stall@example.com")

	if w := do(r, "GET", "/api/v1/exhibitions/current", stall, "", nil); w.Code != 404 {
		t.Fatalf("no exhibition on today: %d %s", w.Code, w.Body)
	}
	today := svc.ExhibitionDay(time.Now())
	e, err := svc.CreateExhibition(ctx, service.ExhibitionInput{Name: "GGJS", StartsOn: today, EndsOn: today}, 0)
	if err != nil {
		t.Fatal(err)
	}
	w := do(r, "GET", "/api/v1/exhibitions/current", stall, "", nil)
	var cur struct {
		ID int64 `json:"id"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &cur) != nil || cur.ID != e.ID {
		t.Fatalf("current exhibition: %d %s", w.Code, w.Body)
	}
	c, err := svc.AddCustomer(ctx, 0, service.CustomerInput{Name: "Mehta", Mobile: "9876511111"}, 0)
	if err != nil {
		t.Fatal(err)
	}

	lookup := func() (visited *bool) {
		t.Helper()
		w := do(r, "GET", fmt.Sprintf("/api/v1/customers/lookup?country_code=91&mobile=9876511111&exhibition_id=%d", e.ID), stall, "", nil)
		var out struct {
			ID      int64 `json:"id"`
			Visited *bool `json:"visited"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ID != c.ID {
			t.Fatalf("lookup: %d %s", w.Code, w.Body)
		}
		return out.Visited
	}
	if v := lookup(); v == nil || *v {
		t.Fatalf("before marking: %v", v)
	}
	if w := do(r, "GET", "/api/v1/customers/lookup?mobile=9876511111&exhibition_id=x", stall, "", nil); w.Code != 400 {
		t.Errorf("bad exhibition_id: %d", w.Code)
	}
	path := fmt.Sprintf("/api/v1/exhibitions/%d/visitors/%d", e.ID, c.ID)
	for i, want := range []bool{false, true} {
		w := do(r, "POST", path, stall, "", nil)
		var out struct {
			Already bool `json:"already"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Already != want {
			t.Fatalf("mark visit %d: %d %s", i, w.Code, w.Body)
		}
	}
	if v := lookup(); v == nil || !*v {
		t.Fatalf("after marking: %v", v)
	}
	if w := do(r, "POST", fmt.Sprintf("/api/v1/exhibitions/%d/visitors/%d", e.ID, c.ID+999), stall, "", nil); w.Code != 404 {
		t.Errorf("unknown customer: %d", w.Code)
	}

	// Reception's today counter.
	w = do(r, "GET", fmt.Sprintf("/api/v1/exhibitions/%d/day-stats?day=%s", e.ID, today), stall, "", nil)
	var st struct {
		Visitors  int `json:"visitors"`
		Returning int `json:"returning"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil || st.Visitors != 1 {
		t.Errorf("day stats: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", fmt.Sprintf("/api/v1/exhibitions/%d/day-stats?day=bad", e.ID), stall, "", nil); w.Code != 400 {
		t.Errorf("bad day: %d", w.Code)
	}

	// The city suggestions for the staff form.
	if w := do(r, "GET", "/api/v1/customers/cities", stall, "", nil); w.Code != 200 {
		t.Errorf("reception reads the city list: %d", w.Code)
	}

	// Stall pictures: reception sees them, only an admin adds or removes them.
	if w := do(r, "GET", fmt.Sprintf("/api/v1/exhibitions/%d/stall-assets", e.ID), stall, "", nil); w.Code != 200 {
		t.Errorf("reception lists stall pictures: %d", w.Code)
	}
	for _, p := range []struct{ method, path string }{
		{"POST", fmt.Sprintf("/api/v1/exhibitions/%d/stall-assets?title=x", e.ID)},
		{"POST", "/api/v1/stall-assets?title=x"},
		{"GET", "/api/v1/stall-assets"},
		{"DELETE", "/api/v1/stall-assets/1"},
	} {
		if w := do(r, p.method, p.path, stall, "", nil); w.Code != 403 {
			t.Errorf("reception %s %s: %d, want 403", p.method, p.path, w.Code)
		}
	}
}
