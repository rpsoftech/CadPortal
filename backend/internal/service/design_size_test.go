package service

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDesignSizeFlowsToOrdersAndTags(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	cat := firstCategoryID(t, s, "Pendants")
	d, err := s.CreateDesign(ctx, DesignInput{Code: "Lakshmiji-1-1", Name: "Lakshmi ji", CategoryID: cat, Size: " 6 inch "})
	if err != nil || d.Size != "6 inch" {
		t.Fatalf("create = %+v, %v", d, err)
	}
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "Too-long", CategoryID: cat, Size: strings.Repeat("x", 41)}); !errors.Is(err, ErrInvalid) {
		t.Errorf("long size: %v", err)
	}
	u, err := s.UpdateDesign(ctx, d.ID, DesignInput{Name: "Lakshmi ji", CategoryID: cat, Size: "7 inch"})
	if err != nil || u.Size != "7 inch" || u.Code != "Lakshmiji-1-1" {
		t.Fatalf("update = %+v, %v", u, err)
	}
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "Ganesh-1-1", Name: "Ganesh", CategoryID: cat}); err != nil {
		t.Fatal(err)
	}

	e := newExhibition(t, s)
	c, err := s.AddCustomer(ctx, e.ID, CustomerInput{Name: "Ramesh", Mobile: "9876543210"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.CreateExhibitionOrder(ctx, e.ID, ExOrderInput{CustomerID: c.ID, Lines: []ExOrderLineInput{
		{DesignCode: "Lakshmiji-1-1", Pieces: 1, Purity: "999"},                 // the design's size
		{DesignCode: "Lakshmiji-1-1", Pieces: 2, Purity: "999", Size: "9 inch"}, // a custom size
		{DesignCode: "Ganesh-1-1", Pieces: 1, Purity: "999"},                    // no size
	}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if o.Lines[0].Size != "7 inch" || o.Lines[1].Size != "9 inch" || o.Lines[2].Size != "" {
		t.Errorf("line sizes = %q %q %q", o.Lines[0].Size, o.Lines[1].Size, o.Lines[2].Size)
	}
	if msg := ExOrderMessage(o); !strings.Contains(msg, "Lakshmiji-1-1 - size 9 inch - 2 pc") || !strings.Contains(msg, "3. Ganesh-1-1 - 1 pc") {
		t.Errorf("message = %q", msg)
	}

	items, err := s.TagItems(ctx, TagsRequest{Codes: []string{"ganesh-1-1", "LAKSHMIJI-1-1"}, Copies: 2})
	if err != nil || len(items) != 4 || items[0].Code != "Ganesh-1-1" || items[2].Size != "7 inch" {
		t.Fatalf("tags = %+v, %v", items, err)
	}
	if all, err := s.TagItems(ctx, TagsRequest{CategoryID: cat}); err != nil || len(all) != 2 {
		t.Errorf("category tags = %+v, %v", all, err)
	}
	var ude *UnknownDesignsError
	if _, err := s.TagItems(ctx, TagsRequest{Codes: []string{"Nope-1"}}); !errors.As(err, &ude) {
		t.Errorf("unknown code: %v", err)
	}
	if _, err := s.TagItems(ctx, TagsRequest{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty request: %v", err)
	}
}

func TestWeightTags(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	cat := firstCategoryID(t, s, "Rings")
	ds, err := s.CreateDesign(ctx, DesignInput{Code: "LR-Sample-1", Name: "Sample", CategoryID: cat})
	if err != nil {
		t.Fatal(err)
	}
	vol := d("200")
	if _, err := s.CreateVariation(ctx, ds.ID, BaseInput{VolumeMM3: &vol}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "LR-Sample-2", Name: "No variation", CategoryID: cat}); err != nil {
		t.Fatal(err)
	}
	items, err := s.TagItems(ctx, TagsRequest{Codes: []string{"LR-Sample-1", "LR-Sample-2"}, Format: TagFormatWeights, MetalCodes: []string{"22ky", "18KR"}})
	if err != nil {
		t.Fatal(err)
	}
	// 200 mm3: 22KY 3.550 g, 18KR 3.050 g (the CLAUDE.md fixtures), heaviest alloy first.
	got := items[0].Weights
	if len(got) != 2 || got[0].Metal != "22KY" || got[0].GrossG != "3.550" || got[1].Metal != "18KR" || got[1].GrossG != "3.050" {
		t.Errorf("weights = %+v", got)
	}
	if len(items[1].Weights) != 0 {
		t.Errorf("a design with no variation has weights: %+v", items[1].Weights)
	}
	for _, metals := range [][]string{nil, {"22KY", "18KY", "18KR", "14KY", "9KY"}} {
		if _, err := s.TagItems(ctx, TagsRequest{Codes: []string{"LR-Sample-1"}, Format: TagFormatWeights, MetalCodes: metals}); !errors.Is(err, ErrInvalid) {
			t.Errorf("metals %v: %v", metals, err)
		}
	}
}
