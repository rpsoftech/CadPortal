package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Reception types a number: a saved customer comes back with the shop's other numbers and whether they are
// already a visitor of today's exhibition, and "Mark today's visit" records them once without changing them.
func TestReceptionLookupAndMarkVisit(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	e, err := s.CreateExhibition(ctx, ExhibitionInput{Name: "GGJS", StartsOn: "2026-12-26", EndsOn: "2026-12-28"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	shop, err := s.AddCustomer(ctx, 0, CustomerInput{Name: "Mehta Jewellers", Mobile: "9876511111", City: "Rajkot", ShopName: "Mehta"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddContacts(ctx, shop.ID, []ContactInput{{Name: "Ravi", Role: "manager", Mobile: "9876522222"}}, false, 0); err != nil {
		t.Fatal(err)
	}

	m, err := s.LookupVisitor(ctx, "91", "9876511111", e.ID)
	if err != nil || m.ID != shop.ID || m.Visited == nil || *m.Visited || len(m.Contacts) != 1 || m.Contacts[0].Mobile != "9876522222" {
		t.Fatalf("before the visit: %+v %v", m, err)
	}
	if m, _ := s.LookupVisitor(ctx, "91", "9876511111", 0); m.Visited != nil {
		t.Errorf("without an exhibition the lookup must not answer visited: %+v", m.Visited)
	}

	got, err := s.MarkVisit(ctx, e.ID, shop.ID, 0)
	if err != nil || got.Already || got.Customer.ID != shop.ID || got.Customer.City != "Rajkot" {
		t.Fatalf("mark visit: %+v %v", got, err)
	}
	again, err := s.MarkVisit(ctx, e.ID, shop.ID, 0)
	if err != nil || !again.Already {
		t.Fatalf("mark visit twice: %+v %v", again, err)
	}
	if m, _ := s.LookupVisitor(ctx, "91", "9876522222", e.ID); m.Visited == nil || !*m.Visited || m.MatchedContact == nil {
		t.Errorf("shop number after the visit: %+v", m)
	}
	vs, err := s.ListExhibitionVisitors(ctx, e.ID)
	if err != nil || len(vs) != 1 || vs[0].ID != shop.ID || vs[0].HasCardPhoto {
		t.Errorf("visitors: %+v %v", vs, err)
	}

	if _, err := s.MarkVisit(ctx, e.ID, shop.ID+999, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown customer: %v, want not found", err)
	}
	if _, err := s.MarkVisit(ctx, e.ID+999, shop.ID, 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown exhibition: %v, want not found", err)
	}
}

// The add form's tick defaults to the exhibition on today, counted at the exhibition's time zone.
func TestCurrentExhibition(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	ist := time.FixedZone("IST", 5*3600+1800)
	s.ExhibitionTZ = ist
	if _, err := s.CurrentExhibition(ctx, time.Date(2026, 12, 26, 10, 0, 0, 0, ist)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no exhibitions: %v", err)
	}
	dec, err := s.CreateExhibition(ctx, ExhibitionInput{Name: "GGJS Dec", StartsOn: "2026-12-26", EndsOn: "2026-12-28"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	jan, err := s.CreateExhibition(ctx, ExhibitionInput{Name: "GGJS Jan", StartsOn: "2027-01-01", EndsOn: "2027-01-03"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		at   time.Time
		want int64
	}{
		{time.Date(2026, 12, 26, 9, 0, 0, 0, ist), dec.ID},
		{time.Date(2026, 12, 28, 23, 30, 0, 0, ist), dec.ID},
		// 20:00 UTC on Dec 31 is already Jan 1 in India.
		{time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC), jan.ID},
		{time.Date(2026, 12, 30, 12, 0, 0, 0, ist), 0},
	} {
		got, err := s.CurrentExhibition(ctx, tc.at)
		if tc.want == 0 {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("%v: got %+v %v, want none", tc.at, got.Name, err)
			}
			continue
		}
		if err != nil || got.ID != tc.want {
			t.Errorf("%v: got %d %v, want %d", tc.at, got.ID, err, tc.want)
		}
	}
}
