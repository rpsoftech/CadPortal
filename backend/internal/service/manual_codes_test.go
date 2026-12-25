package service

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNormalizeManualCode(t *testing.T) {
	for in, want := range map[string]string{
		"":                 "",
		"  Lakshmiji-1-1 ": "Lakshmiji-1-1",
		"GANESH_2_3":       "GANESH_2_3",
		"LR0001":           "LR0001",
		"Ab":               "Ab",
	} {
		got, err := NormalizeManualCode(in)
		if err != nil || got != want {
			t.Errorf("NormalizeManualCode(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"Lakshmi ji-1-1", "-Lakshmiji", "Lakshmiji-", "Lakshmiji--1", "Lakshmiji-1-V1", "lakshmiji-v2",
		"a", strings.Repeat("a", 41), "Ganesh/1", "Ganesh.1", "गणेश-1",
	} {
		if _, err := NormalizeManualCode(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("NormalizeManualCode(%q) should be refused, got %v", in, err)
		}
	}
}

func TestCreateDesignWithManualCode(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	cats, err := s.ListCategories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cat := cats[0] // no code prefix yet: a typed code does not need one

	dz, err := s.CreateDesign(ctx, DesignInput{Code: "Lakshmiji-1-1", Name: "Lakshmi ji", CategoryID: cat.ID})
	if err != nil || dz.Code != "Lakshmiji-1-1" {
		t.Fatalf("create = %+v, %v", dz, err)
	}
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "lakshmiji-1-1", CategoryID: cat.ID}); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate differing only in capitals: %v", err)
	}
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "Lakshmiji-1-2", CategoryID: 999999}); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown category: %v", err)
	}
	// The code never changes on update.
	u, err := s.UpdateDesign(ctx, dz.ID, DesignInput{Code: "Other-1", Name: "renamed", CategoryID: cat.ID})
	if err != nil || u.Code != "Lakshmiji-1-1" {
		t.Errorf("update = %+v, %v", u, err)
	}
	// Variations follow the design code.
	vol := d("200")
	v, err := s.CreateVariation(ctx, dz.ID, BaseInput{VolumeMM3: &vol})
	if err != nil || v.Code != "Lakshmiji-1-1-V1" {
		t.Errorf("variation = %+v, %v", v, err)
	}
	// Automatic numbering still works beside typed codes, and skips a typed code that looks like one.
	if _, err := s.UpdateCategory(ctx, cat.ID, cat.Name, "ID"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "id0001", CategoryID: cat.ID}); err != nil {
		t.Fatal(err)
	}
	auto, err := s.CreateDesign(ctx, DesignInput{CategoryID: cat.ID})
	if err != nil || auto.Code != "ID0002" {
		t.Errorf("automatic code next to a typed id0001 = %+v, %v", auto, err)
	}
}

func TestImportDesignsWithManualCodes(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	setPrefixes(t, s)
	if _, err := s.CreateDesign(ctx, DesignInput{Code: "Ganesh-1-1", CategoryID: firstCategoryID(t, s, "Pendants")}); err != nil {
		t.Fatal(err)
	}
	rows := []ImportRow{
		{Line: 2, Code: "Lakshmiji-1-1", Name: "Lakshmi ji", Category: "Pendants", RefWeightG: "12.5", RefMetal: "18KY"},
		{Line: 3, Code: "LAKSHMIJI-1-1", RefWeightG: "13", RefMetal: "18KY"}, // same design, capitals ignored: a second variation
		{Line: 4, Code: "Lakshmiji-1-2", Name: "Lakshmi ji", Category: "Pendants"},
		{Line: 5, Name: "Auto", Category: "Pendants"},
	}
	res, err := s.ImportDesigns(ctx, rows, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 || res.Designs != 3 || res.Variations != 2 {
		t.Fatalf("result = %+v", res)
	}
	if strings.Join(res.Codes, ",") != "Lakshmiji-1-1,Lakshmiji-1-2,LP0001" {
		t.Errorf("codes = %v", res.Codes)
	}

	bad, err := s.ImportDesigns(ctx, []ImportRow{
		{Line: 2, Code: "GANESH-1-1", Category: "Pendants"},
		{Line: 3, Code: "Ganesh 1-2", Category: "Pendants"},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	byLine := map[int]string{}
	for _, e := range bad.Errors {
		byLine[e.Line] += e.Message
	}
	if !strings.Contains(byLine[2], "already exists") || !strings.Contains(byLine[3], "no spaces") {
		t.Errorf("errors = %+v", bad.Errors)
	}
}

func firstCategoryID(t *testing.T, s *Service, name string) int64 {
	t.Helper()
	cats, err := s.ListCategories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cats {
		if c.Name == name {
			return c.ID
		}
	}
	t.Fatalf("no category %s", name)
	return 0
}
