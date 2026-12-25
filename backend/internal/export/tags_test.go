package export

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

func TestRenderItemTagsOnePagePerTag(t *testing.T) {
	compress = false
	defer func() { compress = true }()
	pdf, err := RenderItemTags([]service.TagItem{
		{Code: "Lakshmiji-1-1", Size: "6 inch"}, {Code: "Ganesh-12-3"}, {Code: "A-very-long-design-code-123"},
	}, TagSize{}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal("not a PDF")
	}
	if n := strings.Count(string(pdf), "/Type /Page\n"); n != 3 {
		t.Errorf("pages = %d, want 3", n)
	}
	// 81 x 12 mm is 229.61 x 34.02 points.
	if !strings.Contains(string(pdf), "229.61") || !strings.Contains(string(pdf), "34.02") {
		t.Error("page is not 81 x 12 mm")
	}
	if _, err := RenderItemTags(nil, TagSize{WidthMM: 10, HeightMM: 12}, false, false); err == nil {
		t.Error("a 10 mm tag should be refused")
	}
}

func TestFoldedTags(t *testing.T) {
	compress = false
	defer func() { compress = true }()
	items := []service.TagItem{
		{Code: "Lakshmiji-1-1", Size: "6 inch", Weights: []service.TagWeight{{Metal: "22KY", GrossG: "12.345"}, {Metal: "18KY", GrossG: "10.010"}, {Metal: "925", GrossG: "8.700"}, {Metal: "999", GrossG: "9.100"}, {Metal: "14KY", GrossG: "7.000"}}},
		{Code: "Ganesh-12-3"},
	}
	for _, weights := range []bool{false, true} {
		pdf, err := RenderItemTags(items, TagSize{}, weights, true)
		if err != nil || strings.Count(string(pdf), "/Type /Page\n") != 2 {
			t.Fatalf("weights=%v: %v", weights, err)
		}
		s := string(pdf)
		if weights && (!strings.Contains(s, "18KY 10.010g") || !strings.Contains(s, "999 9.100g") || strings.Contains(s, "14KY 7.000g") || !strings.Contains(s, "No weight yet")) {
			t.Error("four weights at most, shared between the halves")
		}
		if !weights && strings.Count(s, "Size 6 inch") != 2 {
			t.Error("size should print on both halves")
		}
	}
	if _, err := RenderItemTags(items, TagSize{WidthMM: 50, HeightMM: 12}, false, true); err == nil {
		t.Error("a 50 mm tag is too short for two halves")
	}
	if _, err := RenderItemTags(items, TagSize{FoldMM: 45, Half2MM: 45}, false, true); err == nil {
		t.Error("two 45 mm halves do not fit an 81 mm tag")
	}
	if _, err := RenderItemTags(items, TagSize{Half2MM: 5}, false, true); err == nil {
		t.Error("a 5 mm second half should be refused")
	}
	if _, err := RenderItemTags(items, TagSize{FoldMM: 29.4}, false, true); err != nil {
		t.Errorf("a 29.4 mm fold: %v", err)
	}
	// Moved 1.7 mm right: every page's drawing is wrapped in a move of 1.7 mm (4.82 points).
	compress = false
	pdf, err := RenderItemTags(items, TagSize{ShiftMM: 1.7}, false, true)
	if err != nil || strings.Count(string(pdf), "1.00000 0.00000 0.00000 1.00000 4.81890 -0.00000 cm") != 2 {
		t.Errorf("shift: %v", err)
	}
	if _, err := RenderItemTags(items, TagSize{ShiftMM: -12}, false, true); err == nil {
		t.Error("a 12 mm shift should be refused")
	}
}

// The 1st and 3rd weights go on the front half, the 2nd and 4th on the back (Keyur, Dec 25).
func TestTagHalfLinesAlternate(t *testing.T) {
	ws := []service.TagWeight{{Metal: "22KY", GrossG: "1"}, {Metal: "18KY", GrossG: "2"}, {Metal: "925"}, {Metal: "999", GrossG: "4"}}
	id := func(s string) string { return s }
	front, back := tagHalfLines(service.TagItem{Weights: ws}, true, id)
	if strings.Join(front, ",") != "22KY 1g,925 -" || strings.Join(back, ",") != "18KY 2g,999 4g" {
		t.Errorf("front %v back %v", front, back)
	}
	front, back = tagHalfLines(service.TagItem{Weights: ws[:1]}, true, id)
	if len(front) != 1 || len(back) != 0 {
		t.Errorf("one weight: front %v back %v", front, back)
	}
	front, back = tagHalfLines(service.TagItem{Size: "5"}, false, id)
	if front[0] != "Size 5" || back[0] != "Size 5" {
		t.Errorf("size: %v %v", front, back)
	}
}

func TestWeightLine(t *testing.T) {
	if got := weightLine([]service.TagWeight{{Metal: "22KY", GrossG: "3.550"}, {Metal: "18KY", GrossG: "3.116"}, {Metal: "18KR"}}); got != "22KY 3.550g  18KY 3.116g  18KR -" {
		t.Errorf("weightLine = %q", got)
	}
	if got := weightLine(nil); got != "No weight yet" {
		t.Errorf("empty = %q", got)
	}
}

func TestBackupSlips(t *testing.T) {
	pdf, err := RenderBackupSlips("GGJS 2026", 2)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal(err)
	}
}
