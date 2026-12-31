package export

import (
	"bytes"
	"encoding/csv"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/rpsoftech/cad-portal/backend/internal/calc"
	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestWriteCostingCSV(t *testing.T) {
	cost := calc.Compute(calc.CostInput{
		NetG: d("3.050"), WastagePct: d("10"), GoldRatePerG: d("6000"),
		StoneLines: []calc.StoneCostLine{{LineCarats: d("0.3470"), RatePerCt: d("50000")}},
		SettingPcs: 37, SettingRatePerPc: d("25"),
	})
	rows := []service.CostRow{
		{VariationCode: "LR001-V1", MetalCode: "18KR", StoneCode: "2HD", NetG: d("3.050"),
			WastagePct: d("10"), GoldRatePerG: d("6000"), SettingRatePerPc: d("25"), Cost: cost},
		// Hostile design code must not become a formula.
		{VariationCode: "=HYPERLINK(\"x\")-V1", MetalCode: "18KR", StoneCode: "2HD", Cost: cost},
	}
	var buf bytes.Buffer
	if err := WriteCostingCSV(&buf, rows); err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || strings.Join(recs[0], ",") != strings.Join(CostingHeader, ",") {
		t.Fatalf("records = %v", recs)
	}
	want := []string{"LR001-V1", "18KR", "2HD", "3.050", "10", "3.355", "6000", "20130.00",
		"0.3470", "0.0694", "17350.00", "37", "25", "925.00", "38405.00",
		"0.3470 ct x 50000.00/ct"}
	for i, w := range want {
		if recs[1][i] != w {
			t.Errorf("col %s = %q want %q", CostingHeader[i], recs[1][i], w)
		}
	}
	if !strings.HasPrefix(recs[2][0], "'=") {
		t.Errorf("formula not neutralised: %q", recs[2][0])
	}
}

var testBrand = Brand{Name: "Silver Line"}

func TestRenderJobBagPDF(t *testing.T) {
	compress = false
	defer func() { compress = true }()

	bom := service.BOMResult{
		StoneCode: "2HD", TotalPcs: 37, TotalCarats: d("0.3470"), StoneWeightG: d("0.069"),
		Lines: []service.BOMLineOut{
			{SizeMM: d("1.10"), StoneCount: 24, StoneCode: "2HD", CaratsPerStone: d("0.0070"), LineCarats: d("0.1680"), LineWeightG: d("0.0336")},
			{SizeMM: d("2.50"), StoneCount: 1, StoneCode: "2HD", Locked: true, CaratsPerStone: d("0.0650"), LineCarats: d("0.0650"), LineWeightG: d("0.0130")},
		},
	}
	jb := service.JobBag{
		DesignCode: "LR001", DesignName: "Rose Halo – Ring", Category: "Rings", Tags: []string{"Women", "Floral"},
		VariationCode: "LR001-V1", BaseInput: "Volume 200.000 mm3", MetalCode: "18KR",
		NetG: d("3.050"), GrossG: d("3.119"), BOM: bom,
		File3dmName: "rose.3dm", File3dmSHA256: strings.Repeat("ab", 32),
		GeneratedAt: time.Date(2026, 10, 20, 9, 30, 0, 0, time.UTC),
	}
	pdf, err := RenderJobBagPDF(testBrand, jb)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(pdf), []byte("%%EOF")) {
		t.Fatal("not a well-formed PDF")
	}
	for _, s := range []string{"JOB BAG", "LR001-V1", "3.119 g", "0.3470", "0.0336", "0.0694", "Line g", "locked", "not uploaded", strings.Repeat("ab", 32)} {
		if !bytes.Contains(pdf, []byte(s)) {
			t.Errorf("PDF missing %q", s)
		}
	}

	// No seats still renders.
	jb.BOM.Lines, jb.BOM.TotalPcs = nil, 0
	if _, err := RenderJobBagPDF(testBrand, jb); err != nil {
		t.Errorf("no seats: %v", err)
	}
}

func jobBagFixture() service.JobBag {
	return service.JobBag{
		DesignCode: "LR0001", DesignName: "Lotus", Category: "Rings", Tags: []string{"Floral"},
		VariationCode: "LR0001-V1", BaseInput: "Volume 200.000 mm3", MetalCode: "18KR",
		NetG: d("3.050"), GrossG: d("3.119"),
		BOM:         service.BOMResult{StoneCode: "2HD"},
		GeneratedAt: time.Date(2026, 10, 20, 9, 30, 0, 0, time.UTC),
	}
}

func testJPEG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 80, 255})
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil) //nolint:errcheck
	return b.Bytes()
}

func TestJobBagPDFShowsThePhotoWhenThereIsOne(t *testing.T) {
	compress = false
	defer func() { compress = true }()

	without, err := RenderJobBagPDF(testBrand, jobBagFixture())
	if err != nil {
		t.Fatal(err)
	}
	images := func(pdf []byte) int { return bytes.Count(pdf, []byte("/Subtype /Image")) }
	if !bytes.Contains(without, []byte("(SILVER LINE)")) {
		t.Error("the job bag should carry the firm's name")
	}
	// The firm's logo is a PNG from Settings; only a design photo is a JPEG (DCTDecode).
	var logo bytes.Buffer
	png.Encode(&logo, image.NewNRGBA(image.Rect(0, 0, 40, 50))) //nolint:errcheck
	branded, err := RenderJobBagPDF(Brand{Name: "Silver Line", Logo: logo.Bytes()}, jobBagFixture())
	if err != nil || images(branded) <= images(without) {
		t.Errorf("the job bag should carry the logo: %d images, %d without one, %v", images(branded), images(without), err)
	}
	if broken, err := RenderJobBagPDF(Brand{Name: "Silver Line", Logo: []byte("not a picture")}, jobBagFixture()); err != nil || !bytes.Contains(broken, []byte("(SILVER LINE)")) {
		t.Errorf("a broken logo spoils the job bag: %v", err)
	}
	if bytes.Contains(without, []byte("/DCTDecode")) {
		t.Error("a job bag without a photo should hold no JPEG")
	}

	for name, size := range map[string][2]int{"landscape": {480, 320}, "portrait": {240, 480}, "tiny": {16, 16}} {
		jb := jobBagFixture()
		jb.Photo = testJPEG(size[0], size[1])
		pdf, err := RenderJobBagPDF(testBrand, jb)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !bytes.Contains(pdf, []byte("/Subtype /Image")) || !bytes.Contains(pdf, []byte("/DCTDecode")) {
			t.Errorf("%s: the photo is not in the PDF", name)
		}
		if !bytes.Contains(pdf, []byte("LR0001-V1")) {
			t.Errorf("%s: the text is gone", name)
		}
	}
}

func TestJobBagPDFSurvivesAPhotoThatCannotBeUsed(t *testing.T) {
	for name, bad := range map[string][]byte{
		"garbage":   []byte("not an image"),
		"truncated": testJPEG(200, 200)[:100],
		"png bytes": []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"),
	} {
		jb := jobBagFixture()
		jb.Photo = bad
		pdf, err := RenderJobBagPDF(testBrand, jb)
		if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
			t.Errorf("%s: the sheet must still be made: %v", name, err)
		}
	}
}

func TestWriteCostingCSVShowsHowEachStoneLineWasPriced(t *testing.T) {
	cost := calc.Compute(calc.CostInput{
		NetG: d("3.050"), WastagePct: d("10"), GoldRatePerG: d("6000"),
		StoneLines: []calc.StoneCostLine{
			{LineCarats: d("0.1680"), ExactCarats: d("0.1680"), Pcs: 24, Basis: "pc", RatePerPc: d("100")},
			{LineCarats: d("0.1140"), ExactCarats: d("0.1140"), Pcs: 12, Basis: "g", RatePerG: d("5000")},
			{LineCarats: d("0.0650"), ExactCarats: d("0.0650"), Pcs: 1, Basis: "ct", RatePerCt: d("50000")},
		},
		SettingPcs: 37, SettingRatePerPc: d("25"),
	})
	var buf bytes.Buffer
	if err := WriteCostingCSV(&buf, []service.CostRow{{VariationCode: "LR001-V1", MetalCode: "18KR", StoneCode: "2HD", Cost: cost}}); err != nil {
		t.Fatal(err)
	}
	recs, _ := csv.NewReader(&buf).ReadAll()
	last := recs[1][len(recs[1])-1]
	if want := "24 pcs x 100.00/pc; 0.0228 g x 5000.00/g; 0.0650 ct x 50000.00/ct"; last != want {
		t.Errorf("stone_pricing = %q want %q", last, want)
	}
	// 2400.00 + 0.0228 x 5000 = 114.00 + 3250.00
	if got := recs[1][10]; got != "5764.00" {
		t.Errorf("stone_cost = %s want 5764.00", got)
	}
}

func TestWriteCostingSheetCSVNamesTheStonesLeftOut(t *testing.T) {
	row := service.SheetRow{VariationCode: "LR1-V1", MetalCode: "18KR", StoneCode: "2HD", IgnoredStones: "1 x 6.00 mm"}
	var with bytes.Buffer
	if err := WriteCostingSheetCSV(&with, []service.SheetRow{row}, service.SheetTotals{}, nil); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(with.String()), "\n")
	if !strings.HasSuffix(lines[0], ",ignored_stones") || !strings.HasSuffix(lines[1], ",1 x 6.00 mm") {
		t.Errorf("a sheet that left stones out must say which in its last column:\n%s", with.String())
	}
	row.IgnoredStones = ""
	var without bytes.Buffer
	if err := WriteCostingSheetCSV(&without, []service.SheetRow{row}, service.SheetTotals{}, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(without.String(), "ignored_stones") {
		t.Errorf("a sheet that left nothing out has no such column:\n%s", without.String())
	}
}
