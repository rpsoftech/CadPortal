package export

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func slipLine(no int) SlipLine {
	return SlipLine{
		No: no, Item: fmt.Sprintf("Item-%d", no), Purity: "22KY", Metal: "gold",
		Gross: d("101.250"), Net: d("100.000"), Touch: d("91.6"), Wastage: d("3"),
		LabourType: "per_gram", LabourValue: d("50"), Fine: d("94.600"), LabourRs: d("5000.00"),
	}
}

func slipDoc(kind string, lines int) SlipDoc {
	doc := SlipDoc{
		Kind: kind, Number: "EST-0001", Date: "2027-01-01", Generated: "01 Jan 2027 11:00",
		PartyName: "Asha Jewellers", PartyMobile: "+91 9800000000", Notes: "Exhibition counter 2",
	}
	for i := 1; i <= lines; i++ {
		l := slipLine(i)
		doc.Lines = append(doc.Lines, l)
		doc.Gross = doc.Gross.Add(l.Gross)
		doc.Net = doc.Net.Add(l.Net)
		doc.FineGold = doc.FineGold.Add(l.Fine)
		doc.LabourRs = doc.LabourRs.Add(l.LabourRs)
	}
	return doc
}

// renderSlip draws the slip uncompressed and, with SLIP_OUT set to a folder, keeps a copy to look at.
func renderSlip(t *testing.T, name string, doc SlipDoc) (string, []string) {
	t.Helper()
	compress = false
	defer func() { compress = true }()
	pdf, err := RenderEstimateSlip(testBrand, doc)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(pdf), []byte("%%EOF")) {
		t.Fatal("not a well-formed PDF")
	}
	if dir := os.Getenv("SLIP_OUT"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name+".pdf"), pdf, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return string(pdf), pageStreams(t, pdf)
}

func wantText(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(text, s) {
			t.Errorf("PDF missing %q", s)
		}
	}
}

func TestEstimateSlipOneLine(t *testing.T) {
	text, pages := renderSlip(t, "one", slipDoc("sale", 1))
	if len(pages) != 1 {
		t.Fatalf("%d pages", len(pages))
	}
	// A4 landscape.
	wantText(t, text, "/MediaBox [0 0 841.89 595.28]", "(ESTIMATE)", billNotice, "(EST-0001)", "(2027-01-01)",
		"(Asha Jewellers)", "(Item-1)", "(101.250)", "(100.000)", "(91.6)", "(50/g)", "(94.600)", "(5,000.00)",
		"(Totals)", "(94.600 g)", "(Rs 5,000.00)", "(SILVER LINE)")
	for _, no := range []string{"(Category)", "(Pcs)", "(Pieces)", "(Fine silver)", "CANCELLED", "INVOICE", "GST"} {
		if strings.Contains(text, no) {
			t.Errorf("PDF should not have %q", no)
		}
	}
}

func TestEstimateSlipPaginates(t *testing.T) {
	text, pages := renderSlip(t, "long", slipDoc("sale", 200))
	if len(pages) < 5 {
		t.Fatalf("%d pages", len(pages))
	}
	for _, i := range []int{1, 100, 200} {
		if n := strings.Count(text, fmt.Sprintf("(Item-%d)", i)); n != 1 {
			t.Errorf("line %d appears %d times", i, n)
		}
	}
	if n := strings.Count(text, "(Item)"); n != len(pages) {
		t.Errorf("table header on %d of %d pages", n, len(pages))
	}
	wantText(t, text, fmt.Sprintf("Page %d of %d", len(pages), len(pages)), "(20000.000 g)", "(Rs 10,00,000.00)")
}

func TestEstimateSlipTotalsStayWithTheirHeading(t *testing.T) {
	// Every line count around a page break, so the totals land on each side of it.
	for n := 1; n <= 70; n++ {
		_, pages := renderSlip(t, "break", slipDoc("sale", n))
		for _, p := range pages {
			head := strings.Contains(p, "(Totals)")
			if head != strings.Contains(p, "(Gross weight)") || head != strings.Contains(p, "(Fine gold)") {
				t.Fatalf("%d lines: totals split", n)
			}
		}
	}
}

func TestEstimateSlipLongNamesAndBothMetals(t *testing.T) {
	doc := slipDoc("purchase", 3)
	doc.Lines[0].Item = strings.TrimSpace(strings.Repeat("Antique temple necklace ", 8))
	doc.Lines[1].Item = strings.Repeat("W", 200)
	doc.Lines[1].Purity = "22KY-HALLMARKED-916X"
	doc.Lines[1].Metal = "silver"
	doc.Lines[1].LabourType, doc.Lines[1].LabourValue = "fixed", d("150000")
	doc.Lines[2].Gross, doc.Lines[2].LabourRs = d("123456789012.345"), d("123456789012.50")
	doc.Lines[2].LabourType, doc.Lines[2].LabourValue = "percent", d("2")
	doc.FineSilver = d("12.5")
	text, _ := renderSlip(t, "names", doc)
	wantText(t, text, "(PURCHASE ESTIMATE)", billNotice, "(Silver)", "(Fine gold)", "(Fine silver)", "(12.500 g)",
		"(Rs 1,50,000 fixed)", "(2 %)", "(1,23,45,67,89,012.50)")
	if strings.Contains(text, strings.Repeat("W", 100)) {
		t.Error("a long word should wrap")
	}
}

func TestEstimateSlipOpening(t *testing.T) {
	doc := slipDoc("opening", 2)
	doc.Number, doc.PartyName, doc.PartyMobile = "OPN-0001", "", ""
	doc.Lines[0].Category, doc.Lines[0].Pieces = "Rings", 12
	doc.Lines[1].Category, doc.Lines[1].Pieces = "Pendant Sets", 4
	doc.Lines[1].LabourType, doc.Lines[1].LabourValue = "fine", d("0.5")
	doc.Pieces = 16
	text, _ := renderSlip(t, "opening", doc)
	wantText(t, text, "(OPENING STOCK)", "(Category)", "(Pcs)", "(Rings)", "(Pieces)", "(16)", "(0.5 g fine)")
	for _, no := range []string{billNotice, "(Party)", "(Mobile)"} {
		if strings.Contains(text, no) {
			t.Errorf("PDF should not have %q", no)
		}
	}
}

func TestEstimateSlipPiecesOnASale(t *testing.T) {
	doc := slipDoc("sale", 2)
	doc.Lines[1].Pieces, doc.Pieces = 3, 3
	text, _ := renderSlip(t, "pieces", doc)
	wantText(t, text, "(Pcs)", "(Category)", "(Pieces)")
}

func TestEstimateSlipCancelled(t *testing.T) {
	doc := slipDoc("sale", 60)
	doc.Cancelled = true
	_, pages := renderSlip(t, "cancelled", doc)
	if len(pages) < 2 {
		t.Fatalf("%d pages", len(pages))
	}
	for i, p := range pages {
		if !strings.Contains(p, "(CANCELLED)") {
			t.Errorf("page %d does not say CANCELLED", i+1)
		}
	}
}

func TestEstimateSlipNonLatinText(t *testing.T) {
	doc := slipDoc("sale", 1)
	doc.PartyName, doc.Notes = "આશા જ્વેલર્સ", "line one\nline two 💍"
	doc.Lines[0].Item = strings.Repeat("सोने की चूड़ी ", 14)
	doc.Lines[0].Purity = "२२"
	renderSlip(t, "nonlatin", doc)
}

func TestEstimateSlipLongNotesBreakPages(t *testing.T) {
	doc := slipDoc("sale", 1)
	var lines []string
	for i := 1; i <= 60; i++ {
		lines = append(lines, fmt.Sprintf("note-%d", i))
	}
	doc.Notes = strings.Join(lines, "\n")
	text, pages := renderSlip(t, "notes", doc)
	if len(pages) < 2 {
		t.Fatalf("%d pages", len(pages))
	}
	// Every line once, above the footer (y is in points from the foot of the page).
	for _, l := range lines {
		m := regexp.MustCompile(`([0-9.]+) Td \(`+l+`\)`).FindAllStringSubmatch(text, -1)
		if len(m) != 1 {
			t.Fatalf("%s appears %d times", l, len(m))
		}
		if y, _ := strconv.ParseFloat(m[0][1], 64); y < 45 {
			t.Errorf("%s is off the page or in the footer: y = %v", l, y)
		}
	}
	wantText(t, text, "(Item-1)", "(Totals)")
}

func TestIndianNumber(t *testing.T) {
	for in, want := range map[string]string{
		"0": "0.00", "999": "999.00", "1000": "1,000.00", "123456": "1,23,456.00",
		"12345678.5": "1,23,45,678.50", "-1234567": "-12,34,567.00",
	} {
		if got := indianNumber(d(in), 2); got != want {
			t.Errorf("indianNumber(%s) = %q want %q", in, got, want)
		}
	}
}

// The largest labour total the limits allow (200 lines) fits its box, and longer text would shrink.
func TestEstimateSlipHugeTotalsFit(t *testing.T) {
	doc := slipDoc("sale", 1)
	doc.LabourRs = d("200000000000000.00")
	const huge = "Rs 20,00,00,00,00,00,000.00"
	text, _ := renderSlip(t, "huge", doc)
	wantText(t, text, "("+huge+")")

	pdf, _ := newExPDF("x", "")
	pdf.AddPage()
	pdf.SetFont("Helvetica", "B", 10)
	for _, w := range []float64{50, 30} {
		if billShrink(pdf, huge, 10, w); pdf.GetStringWidth(huge) > w-2 {
			t.Errorf("%.1f mm wide in a box of %.0f mm", pdf.GetStringWidth(huge), w)
		}
	}
}
