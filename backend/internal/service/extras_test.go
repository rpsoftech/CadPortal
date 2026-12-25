package service

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestTopAndLikedDesigns(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{}
	s.WhatsApp = wa
	ctx := context.Background()
	e := newExhibition(t, s)
	cat := firstCategoryID(t, s, "Pendants")
	for _, code := range []string{"Lakshmiji-1-1", "Ganesh-2-1"} {
		if _, err := s.CreateDesign(ctx, DesignInput{Code: code, Name: strings.Split(code, "-")[0], CategoryID: cat, Size: "2 inch"}); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "A", Mobile: "9876500060"}, 0)
	b, _ := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "B", Mobile: "9876500061"}, 0)
	for _, o := range []ExOrderInput{
		{CustomerID: a.ID, Lines: []ExOrderLineInput{{DesignCode: "Ganesh-2-1", Pieces: 2, Purity: "999"}, {DesignCode: "Lakshmiji-1-1", Pieces: 1, Purity: "999"}}},
		{CustomerID: b.ID, Lines: []ExOrderLineInput{{DesignCode: "Lakshmiji-1-1", Pieces: 5, Purity: "999"}}},
	} {
		if _, err := s.CreateExhibitionOrder(ctx, e.ID, o, 0); err != nil {
			t.Fatal(err)
		}
	}
	top, err := s.TopDesigns(ctx, e.ID, "")
	if err != nil || len(top) != 2 || top[0].DesignCode != "Lakshmiji-1-1" || top[0].Pieces != 6 || top[0].Orders != 2 {
		t.Fatalf("top = %+v, %v", top, err)
	}
	if none, _ := s.TopDesigns(ctx, e.ID, "2020-01-01"); len(none) != 0 {
		t.Errorf("another day = %+v", none)
	}

	if _, err := s.LikeDesign(ctx, a.ID, "nope", e.ID, 0); err == nil {
		t.Error("unknown code must be refused")
	}
	if _, err := s.LikeDesign(ctx, a.ID, "ganesh-2-1", e.ID, 0); err != nil {
		t.Fatal(err)
	}
	liked, err := s.LikeDesign(ctx, a.ID, "Lakshmiji-1-1", e.ID, 0)
	if err != nil || len(liked) != 2 {
		t.Fatal(liked, err)
	}
	if err := s.SendLikedDesigns(ctx, a.ID, 0); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		s.SendNextQueued(ctx)
	}
	last := wa.sent[len(wa.sent)-1]
	if !strings.HasPrefix(last, "919876500060|Dear A,") || !strings.Contains(last, "1. Ganesh-2-1 Ganesh - size 2 inch") {
		t.Errorf("liked list = %q", last)
	}
	if _, err := s.SetCustomerOptOut(ctx, b.ID, true); err != nil {
		t.Fatal(err)
	}
	s.LikeDesign(ctx, b.ID, "Ganesh-2-1", e.ID, 0)
	if err := s.SendLikedDesigns(ctx, b.ID, 0); !errors.Is(err, ErrConflict) {
		t.Errorf("opted out: %v", err)
	}
}

func TestSendTopDesigns(t *testing.T) {
	s := newTestService(t)
	wa := &fakeWA{}
	s.WhatsApp = wa
	ctx := context.Background()
	e := newExhibition(t, s)
	cat := firstCategoryID(t, s, "Pendants")
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "Ganesh-2-1", Name: "Ganesh", CategoryID: cat}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendTopDesigns(ctx, e.ID, "", true, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no orders yet: %v", err)
	}
	yes, _ := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Yes", Mobile: "9876500070", WhatsappConsent: true}, 0)
	s.AddCustomer(ctx, e.ID, CustomerInput{Name: "No consent", Mobile: "9876500071"}, 0)
	later, _ := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Opts out later", Mobile: "9876500072", WhatsappConsent: true}, 0)
	if _, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: yes.ID, Lines: []ExOrderLineInput{{DesignCode: "Ganesh-2-1", Pieces: 3, Purity: "999"}}}, 0); err != nil {
		t.Fatal(err)
	}
	// Bulk sends go only to numbers known to be on WhatsApp: none yet, as staff added them unchecked.
	if p, err := s.SendTopDesigns(ctx, e.ID, "", true, 0); err == nil && p.Recipients != 0 {
		t.Fatalf("unchecked numbers in a bulk send: %+v", p)
	}
	// Their welcome messages go through, which shows the numbers are on WhatsApp.
	for i := 0; i < 10; i++ {
		s.SendNextQueued(ctx)
	}
	p, err := s.SendTopDesigns(ctx, e.ID, "", true, 0)
	if err != nil || p.Recipients != 2 || p.Queued || !strings.Contains(p.Message, "1. Ganesh-2-1 Ganesh") {
		t.Fatalf("%+v %v", p, err)
	}
	if r, err := s.SendTopDesigns(ctx, e.ID, "", false, 0); err != nil || !r.Queued {
		t.Fatal(r, err)
	}
	s.SetCustomerOptOut(ctx, later.ID, true)
	for i := 0; i < 10; i++ {
		s.SendNextQueued(ctx)
	}
	last := wa.sent[len(wa.sent)-1]
	if !strings.HasPrefix(last, "919876500070|Our most asked-for designs at GGJS 2026") {
		t.Errorf("sent %q", last)
	}
}
