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
	}, TagSize{}, false)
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
	if _, err := RenderItemTags(nil, TagSize{WidthMM: 10, HeightMM: 12}, false); err == nil {
		t.Error("a 10 mm tag should be refused")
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
