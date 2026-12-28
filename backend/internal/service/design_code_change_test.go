package service

import (
	"context"
	"errors"
	"testing"
)

func TestChangeDesignCode(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	cat := firstCategoryID(t, s, "Pendants")
	d, err := s.CreateDesign(ctx, DesignInput{Code: "Lakshmiji-1-1", Name: "Lakshmi", CategoryID: cat, Size: "7 inch"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateDesign(ctx, DesignInput{Code: "Ganesh-1-1", Name: "Ganesh", CategoryID: cat})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateVariation(ctx, d.ID, BaseInput{VolumeMM3: dp("200")}); err != nil {
		t.Fatal(err)
	}
	e := newExhibition(t, s)
	c, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Ramesh", Mobile: "9876543210"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{
		{DesignCode: "Lakshmiji-1-1", Pieces: 2, Purity: "999"},
	}}, 0)
	if err != nil {
		t.Fatal(err)
	}

	for code, want := range map[string]error{
		"":              ErrInvalid,
		"Lakshmi ji 2":  ErrInvalid,
		"Lakshmiji-1-1": ErrInvalid, // its own number already
		"GANESH-1-1":    ErrConflict,
	} {
		if _, err := s.ChangeDesignCode(ctx, d.ID, code, 0); !errors.Is(err, want) {
			t.Errorf("change to %q: %v, want %v", code, err, want)
		}
	}

	ch, err := s.ChangeDesignCode(ctx, d.ID, " Lakshmi-2-1 ", 0)
	if err != nil || ch.Design.Code != "Lakshmi-2-1" || ch.OldCode != "Lakshmiji-1-1" || ch.VariationsRenamed != 1 || ch.OrderLinesMoved != 1 {
		t.Fatalf("change = %+v, %v", ch, err)
	}

	// The old number still finds the design: the design page, a scanned tag on an order, a reprint.
	got, err := s.GetDesignByCode(ctx, "Lakshmiji-1-1")
	if err != nil || got.ID != d.ID || got.Code != "Lakshmi-2-1" || len(got.Variations) != 1 || got.Variations[0].Code != "Lakshmi-2-1-V1" {
		t.Fatalf("by old number = %+v, %v", got.MasterDesign, err)
	}
	if len(got.EarlierCodes) != 1 || got.EarlierCodes[0].OldCode != "Lakshmiji-1-1" {
		t.Errorf("earlier codes = %+v", got.EarlierCodes)
	}
	o2, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{
		{DesignCode: "lakshmiji-1-1", Pieces: 1, Purity: "999"},
	}}, 0)
	if err != nil || o2.Lines[0].DesignCode != "Lakshmi-2-1" {
		t.Fatalf("order by old number = %+v, %v", o2.Lines, err)
	}
	if again, err := s.GetExhibitionOrder(ctx, o.ID); err != nil || again.Lines[0].DesignCode != "Lakshmi-2-1" {
		t.Errorf("earlier order line = %+v, %v", again.Lines, err)
	}
	items, err := s.TagItems(ctx, TagsRequest{Codes: []string{"LAKSHMIJI-1-1"}})
	if err != nil || len(items) != 1 || items[0].Code != "Lakshmi-2-1" {
		t.Errorf("tags by old number = %+v, %v", items, err)
	}

	// The old number stays taken: no new design and no other design may take it.
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "LAKSHMIJI-1-1", CategoryID: cat}); err == nil {
		t.Error("a new design took an earlier number")
	}
	if _, err := s.ChangeDesignCode(ctx, other.ID, "lakshmiji-1-1", 0); !errors.Is(err, ErrConflict) {
		t.Errorf("another design took an earlier number: %v", err)
	}

	// Going back to its own earlier number is allowed, and that number is current again.
	if ch, err := s.ChangeDesignCode(ctx, d.ID, "Lakshmiji-1-1", 0); err != nil || ch.Design.Code != "Lakshmiji-1-1" {
		t.Fatalf("back = %+v, %v", ch, err)
	}
	got, err = s.GetDesignByCode(ctx, "Lakshmi-2-1")
	if err != nil || got.ID != d.ID || len(got.EarlierCodes) != 1 || got.EarlierCodes[0].OldCode != "Lakshmi-2-1" {
		t.Errorf("after going back = %+v %+v, %v", got.MasterDesign, got.EarlierCodes, err)
	}
	// A change of capitals only keeps no earlier number.
	if _, err := s.ChangeDesignCode(ctx, d.ID, "LAKSHMIJI-1-1", 0); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetDesignByCode(ctx, "LAKSHMIJI-1-1"); len(got.EarlierCodes) != 1 {
		t.Errorf("a change of capitals was kept as an earlier number: %+v", got.EarlierCodes)
	}
}
