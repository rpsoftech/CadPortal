package export

import (
	"archive/zip"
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
		{Code: "Lakshmiji-1-1", Size: "6 inch", Weights: []service.TagWeight{{Metal: "22KY", GrossG: "12.345"}, {Metal: "18KY", GrossG: "10.010"}, {Metal: "925", GrossG: "8.700"}}},
		{Code: "Ganesh-12-3"},
	}
	var seen []string
	tagTextSeen = func(s string) { seen = append(seen, s) }
	defer func() { tagTextSeen = nil }()
	for _, weights := range []bool{false, true} {
		seen = nil
		pdf, err := RenderItemTags(items, TagSize{}, weights, true)
		if err != nil || strings.Count(string(pdf), "/Type /Page\n") != 2 {
			t.Fatalf("weights=%v: %v", weights, err)
		}
		got := strings.Join(seen, "|")
		if weights && (!strings.Contains(got, "18KY 10.010g") || strings.Contains(got, "925 8.700g") || !strings.Contains(got, "No weight yet")) {
			t.Errorf("two weights at most on the back half: %s", got)
		}
		if !weights && strings.Count(got, "Size 6 inch") != 2 {
			t.Errorf("size should print on both halves: %s", got)
		}
		if strings.Count(got, "Lakshmiji-1-1") != 2 {
			t.Errorf("code should print on both halves: %s", got)
		}
	}
	if _, err := RenderItemTags(items, TagSize{WidthMM: 50, HeightMM: 12}, false, true); err == nil {
		t.Error("a 50 mm tag is too short for two halves")
	}
}

// Label printer drivers can drop PDF text (only the QR code printed on the owner's Honeywell
// PC42t), so tag text must be filled outlines like the QR code, with no text in the PDF at all.
func TestTagTextIsOutlinesNotFonts(t *testing.T) {
	compress = false
	defer func() { compress = true }()
	for _, folded := range []bool{false, true} {
		pdf, err := RenderItemTags([]service.TagItem{{Code: "Ganesh-12-3", Size: "6 inch"}}, TagSize{}, false, folded)
		if err != nil {
			t.Fatal(err)
		}
		s := string(pdf)
		if strings.Contains(s, " Tj") || strings.Contains(s, "/BaseFont") {
			t.Errorf("folded=%v: tag still has PDF text or a font", folded)
		}
		if strings.Count(s, " c\n") < 10 {
			t.Errorf("folded=%v: no letter outlines drawn", folded)
		}
		if !strings.Contains(s, "0.000 g") {
			t.Errorf("folded=%v: text is not pure black", folded)
		}
	}
	if w := vecTextWidth("Ganesh-12-3", 10); w < 15 || w > 30 {
		t.Errorf("width at 10 pt = %.2f mm", w)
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

// The picture tags (for the owner's 203 dpi Honeywell PC42t) are 1-bit, one pixel per printer dot.
func TestPictureTags(t *testing.T) {
	items := []service.TagItem{{Code: "Ganesh-12-3", Size: "6 inch"}, {Code: "Ganesh-12-3"}}
	sz, _ := TagSize{}.normalized()
	draw := func(cv tagCanvas, it service.TagItem) error { return drawTag(cv, it, sz, false, true, FoldHalfMM) }
	img, err := tagBitmap(items[0], sz, TagOptions{Folded: true}, draw)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 647 || b.Dy() != 96 {
		t.Errorf("picture is %dx%d dots, want 647x96 (81 x 12 mm at 203 dpi)", b.Dx(), b.Dy())
	}
	ink := func(x0, x1 int) int {
		n := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := x0; x < x1; x++ {
				if img.ColorIndexAt(x, y) == 1 {
					n++
				}
			}
		}
		return n
	}
	half := tagDots(FoldHalfMM)
	if ink(tagDots(12), half) == 0 || ink(half+tagDots(12), 2*half) == 0 {
		t.Error("the code text is missing from a half")
	}
	if ink(2*half+2, img.Bounds().Dx()) != 0 {
		t.Error("the tail should stay blank")
	}
	// Turned round, the first half's QR code lands at the far end, upside down.
	flipped, _ := tagBitmap(items[0], sz, TagOptions{Folded: true, Flip: true}, draw)
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	same := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if img.ColorIndexAt(x, y) == flipped.ColorIndexAt(w-1-x, h-1-y) {
				same++
			}
		}
	}
	if float64(same)/float64(w*h) < 0.99 {
		t.Errorf("flipped tag is not the tag turned round (%d of %d dots match)", same, w*h)
	}
	// Shifted 2 mm right, the ink starts 2 mm later.
	first := func(p interface{ ColorIndexAt(int, int) uint8 }) int {
		for x := 0; x < w; x++ {
			for y := 0; y < h; y++ {
				if p.ColorIndexAt(x, y) == 1 {
					return x
				}
			}
		}
		return -1
	}
	shifted, _ := tagBitmap(items[0], sz, TagOptions{Folded: true, ShiftX: 2}, draw)
	if d := first(shifted) - first(img); d < tagDots(2)-1 || d > tagDots(2)+1 {
		t.Errorf("shift moved the print %d dots, want about %d", d, tagDots(2))
	}

	pdf, ctype, err := RenderTags(items, TagOptions{Folded: true, Output: TagOutputImagePDF})
	if err != nil || ctype != "application/pdf" || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("picture PDF: %v %s", err, ctype)
	}
	zipped, ctype, err := RenderTags(items, TagOptions{Folded: true, Output: TagOutputPNG})
	if err != nil || ctype != "application/zip" {
		t.Fatalf("png zip: %v %s", err, ctype)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil || len(zr.File) != 2 || zr.File[0].Name != "Ganesh-12-3.png" || zr.File[1].Name != "Ganesh-12-3_2.png" {
		t.Fatalf("zip files: %v", err)
	}
	for _, bad := range []TagOptions{{ShiftX: 25}, {HalfMM: 5}, {Output: "gif"}, {Folded: true, HalfMM: 45}} {
		if _, _, err := RenderTags(items, bad); err == nil {
			t.Errorf("options %+v should be refused", bad)
		}
	}
	if _, _, err := RenderTestTag(TagOptions{Output: TagOutputImagePDF}); err != nil {
		t.Errorf("test label: %v", err)
	}
}
