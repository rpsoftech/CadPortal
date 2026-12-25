package export

import (
	"fmt"
	"math"

	"github.com/boombuler/barcode/qr"
	"github.com/go-pdf/fpdf"

	"github.com/rpsoftech/cad-portal/backend/internal/service"
)

// Item tags for a thermal label printer: one tag per page, the page exactly the tag's size, so the
// printer feeds one label per page. The QR code (the design code only, as decided) sits at the left;
// the design code is printed large beside it so staff can type it when a scan fails, with the size
// under it.

const (
	// DefaultTagWidthMM and DefaultTagHeightMM are the owner's tags (Dec 2026): 81 mm long, 12 mm wide.
	DefaultTagWidthMM  = 81.0
	DefaultTagHeightMM = 12.0
	tagMarginMM        = 1.0
	// FoldHalfMM and BackHalfMM are the printable halves of the owner's folding tag, measured with a
	// caliper on a printed tag (Keyur, Dec 25): 27.6 mm each, 55.2 mm printable in all, then a blank
	// tail. TagSize.FoldMM and Half2MM override them per print.
	FoldHalfMM = 27.6
	BackHalfMM = 27.6
	// MaxTagShiftMM bounds TagSize.ShiftMM.
	MaxTagShiftMM   = 10.0
	foldPadMM       = 1.5 // kept clear on each side of the fold
	tagQuietModules = 2   // a narrow quiet zone: the tag is only 12 mm tall
)

// TagSize is the label size; zero values take the defaults. Kept within what a label printer takes.
type TagSize struct {
	WidthMM  float64
	HeightMM float64
	// FoldMM is where a folding tag folds, from its start: the first half's length (0: FoldHalfMM).
	FoldMM float64
	// Half2MM is the second half's printable length (0: BackHalfMM).
	Half2MM float64
	// ShiftMM moves everything on the tag right (negative: left), for a printer that prints off from
	// where it should: the owner's PC42t printed 1.7 mm too far left (Dec 25).
	ShiftMM float64
}

func (t TagSize) normalized() (TagSize, error) {
	if t.WidthMM == 0 {
		t.WidthMM = DefaultTagWidthMM
	}
	if t.HeightMM == 0 {
		t.HeightMM = DefaultTagHeightMM
	}
	if t.FoldMM == 0 {
		t.FoldMM = FoldHalfMM
	}
	if t.Half2MM == 0 {
		t.Half2MM = BackHalfMM
	}
	if t.Half2MM < 10 || t.Half2MM > 60 {
		return t, fmt.Errorf("the second half must be 10 to 60 mm long")
	}
	if math.Abs(t.ShiftMM) > MaxTagShiftMM {
		return t, fmt.Errorf("the print can move at most %g mm left or right", MaxTagShiftMM)
	}
	if t.FoldMM < 10 || t.FoldMM > 60 {
		return t, fmt.Errorf("the fold must be 10 to 60 mm from the start of the tag")
	}
	if t.WidthMM < 20 || t.WidthMM > 200 || t.HeightMM < 8 || t.HeightMM > 100 || t.WidthMM < t.HeightMM*2 {
		return t, fmt.Errorf("tag size must be 20 to 200 mm long, 8 to 100 mm wide, and at least twice as long as wide")
	}
	return t, nil
}

// RenderItemTags draws one tag per page. With weights, the second line holds the gross weight in
// each metal instead of the size. With folded, the tag folds in half (the owner's tags, Dec 2026):
// both halves get the QR code and the code; an item tag prints the same on both halves (with the
// size), a weight tag adds two metal weights at most on the back half. Each half is
// FoldHalfMM long; the rest of the tag is a blank tail. Nothing crosses the fold, which is marked with
// short ticks. Both halves read the right way up when the tag is turned over sideways.
func RenderItemTags(items []service.TagItem, size TagSize, weights, folded bool) ([]byte, error) {
	sz, err := size.normalized()
	if err != nil {
		return nil, err
	}
	if folded && sz.WidthMM < sz.FoldMM+sz.Half2MM {
		return nil, fmt.Errorf("a folded tag must be at least %.1f mm long (halves of %.1f and %.1f mm)", sz.FoldMM+sz.Half2MM, sz.FoldMM, sz.Half2MM)
	}
	orient := "P" // fpdf takes a custom size as width x height in portrait; "L" would swap them
	pdf := fpdf.NewCustom(&fpdf.InitType{
		OrientationStr: orient, UnitStr: "mm", Size: fpdf.SizeType{Wd: sz.WidthMM, Ht: sz.HeightMM},
	})
	pdf.SetCompression(compress)
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle("Item tags", false)
	tr := pdf.UnicodeTranslatorFromDescriptor("")

	for _, it := range items {
		pdf.AddPageFormat(orient, fpdf.SizeType{Wd: sz.WidthMM, Ht: sz.HeightMM})
		pdf.TransformBegin()
		pdf.TransformTranslateX(sz.ShiftMM)
		code := tr(it.Code)
		if !folded {
			qrEnd, err := drawTagQR(pdf, it.Code, 0, sz.HeightMM)
			if err != nil {
				return nil, err
			}
			second := ""
			if it.Size != "" {
				second = "Size " + it.Size
			}
			if weights {
				second = weightLine(it.Weights)
			}
			drawTagText(pdf, code, []string{tr(second)}, qrEnd+1.5, sz.WidthMM-tagMarginMM, sz.HeightMM)
			pdf.TransformEnd()
			continue
		}
		h1, h2 := sz.FoldMM, sz.Half2MM
		// Each half: the QR code and the code, centred in the printable half with a clear edge. An item
		// tag adds the size on both halves; a weight tag shares up to four weights between the halves,
		// the 1st and 3rd on the front, the 2nd and 4th on the back (Keyur, Dec 25).
		front, back := tagHalfLines(it, weights, tr)
		if err := drawHalf(pdf, it.Code, code, front, foldPadMM, h1-foldPadMM, sz.HeightMM); err != nil {
			return nil, err
		}
		if err := drawHalf(pdf, it.Code, code, back, h1+foldPadMM, h1+h2-foldPadMM, sz.HeightMM); err != nil {
			return nil, err
		}
		// Ticks at the fold and where the tail starts, clear of the print.
		pdf.SetLineWidth(0.2)
		for _, x := range []float64{h1, h1 + h2} {
			pdf.Line(x, 0, x, 0.8)
			pdf.Line(x, sz.HeightMM-0.8, x, sz.HeightMM)
		}
		pdf.TransformEnd()
	}
	return output(pdf)
}

// tagHalfLines are the lines under the code on each half of a folding tag.
func tagHalfLines(it service.TagItem, weights bool, tr func(string) string) (front, back []string) {
	if !weights {
		if it.Size == "" {
			return nil, nil
		}
		l := tr("Size " + it.Size)
		return []string{l}, []string{l}
	}
	if len(it.Weights) == 0 {
		return []string{"No weight yet"}, nil
	}
	for i, w := range it.Weights {
		if i == service.MaxTagMetals {
			break
		}
		g := w.GrossG + "g"
		if w.GrossG == "" {
			g = "-"
		}
		if i%2 == 0 {
			front = append(front, tr(w.Metal+" "+g))
		} else {
			back = append(back, tr(w.Metal+" "+g))
		}
	}
	return front, back
}

// drawHalf centres one half's QR code and text between x0 and x1: the code with up to two lines
// under it (the code large over one line, three equal lines for two).
func drawHalf(pdf *fpdf.Fpdf, itemCode, code string, lines []string, x0, x1, heightMM float64) error {
	box := heightMM - 2*tagMarginMM
	const gap = 1.0
	size := func(textX, right float64, dry bool) float64 {
		if len(lines) <= 1 {
			return sizeTagText(pdf, code, lines, textX, right, heightMM, dry)
		}
		return sizeCodeOverLines(pdf, code, lines, textX, right, heightMM, dry)
	}
	w := size(x0+box+gap, x1, true)
	start := x0 + math.Max(0, (x1-x0-box-gap-w)/2)
	if _, err := drawTagQR(pdf, itemCode, start-tagMarginMM, heightMM); err != nil {
		return err
	}
	textX := start + box + gap
	size(textX, textX+w+1e-6, false)
	return nil
}

// sizeCodeOverLines puts the code as large as fits over two weight lines (about 8 pt, the size Keyur
// checked on a real print), placing lines by their capital height so the code uses the space the
// even three-line layout left above it. It draws unless dry and returns the width used.
func sizeCodeOverLines(pdf *fpdf.Fpdf, code string, lines []string, textX, right, heightMM float64, dry bool) float64 {
	const (
		capEm  = 0.718 // Helvetica's capital height, in em
		descEm = 0.21  // its descender (the g of "2.146g")
		gap    = 0.9   // mm between lines
		edge   = 0.6   // mm kept clear at the top and bottom
	)
	textW := right - textX
	fit := func(s string, pt, min float64) float64 {
		pdf.SetFont("Helvetica", "B", pt)
		for pdf.GetStringWidth(s) > textW && pt > min {
			pt -= 0.25
			pdf.SetFontSize(pt)
		}
		return pt
	}
	wPt := 8.0
	for _, l := range lines {
		wPt = fit(l, wPt, 5)
	}
	capW := capEm * wPt * 0.3528
	room := heightMM - 2*edge - float64(len(lines))*(capW+gap) - descEm*wPt*0.3528
	cPt := fit(code, math.Max(wPt, room/(capEm*0.3528)), wPt)
	capC := capEm * cPt * 0.3528
	used := 0.0
	pdf.SetFont("Helvetica", "B", cPt)
	used = math.Max(used, pdf.GetStringWidth(code))
	pdf.SetFont("Helvetica", "B", wPt)
	for _, l := range lines {
		used = math.Max(used, pdf.GetStringWidth(l))
	}
	if dry {
		return used
	}
	total := capC + float64(len(lines))*(gap+capW) + descEm*wPt*0.3528
	y := (heightMM-total)/2 + capC
	pdf.SetFont("Helvetica", "B", cPt)
	pdf.Text(textX, y, code)
	pdf.SetFont("Helvetica", "B", wPt)
	for _, l := range lines {
		y += gap + capW
		pdf.Text(textX, y, l)
	}
	return used
}

// drawTagQR draws the code's QR code at the left of a tag (or of a half starting at x0), as tall as
// the tag allows, and returns where it ends.
func drawTagQR(pdf *fpdf.Fpdf, code string, x0, heightMM float64) (float64, error) {
	box := heightMM - 2*tagMarginMM // the QR code with its quiet zone, a square as tall as the tag allows
	// Medium error correction keeps the modules as large as possible on a small tag.
	bc, err := qr.Encode(code, qr.M, qr.Auto)
	if err != nil {
		return 0, fmt.Errorf("qr code for %s: %w", code, err)
	}
	n := bc.Bounds().Dx()
	mod := box / float64(n+2*tagQuietModules)
	ox, oy := x0+tagMarginMM+tagQuietModules*mod, tagMarginMM+tagQuietModules*mod
	pdf.SetFillColor(0, 0, 0)
	dark := func(x, y int) bool { r, _, _, _ := bc.At(x, y).RGBA(); return r == 0 }
	for y := 0; y < n; y++ {
		for x := 0; x < n; {
			if !dark(x, y) {
				x++
				continue
			}
			start := x
			for x < n && dark(x, y) {
				x++
			}
			pdf.Rect(ox+float64(start)*mod, oy+float64(y)*mod, float64(x-start)*mod, mod, "F")
		}
	}
	return x0 + tagMarginMM + box, nil
}

// drawTagText writes the code as large as fits between textX and right, with optional smaller
// lines under it, centred on the tag's height.
func drawTagText(pdf *fpdf.Fpdf, code string, more []string, textX, right, heightMM float64) {
	sizeTagText(pdf, code, more, textX, right, heightMM, false)
}

// sizeTagText lays the code and its line out as drawTagText does, drawing them unless dry, and
// returns the width they take.
func sizeTagText(pdf *fpdf.Fpdf, code string, more []string, textX, right, heightMM float64, dry bool) float64 {
	textW := right - textX
	second := ""
	if len(more) > 0 {
		second = more[0]
	}
	codePt := heightMM * 1.6 // about 19 pt on a 12 mm tag
	if second != "" {
		codePt = heightMM * 1.15
	}
	pdf.SetFont("Helvetica", "B", codePt)
	for pdf.GetStringWidth(code) > textW && codePt > 5 {
		codePt -= 0.5
		pdf.SetFontSize(codePt)
	}
	lineH := codePt * 0.3528 // points to mm
	codeW := pdf.GetStringWidth(code)
	if second == "" {
		if !dry {
			pdf.SetXY(textX, (heightMM-lineH)/2)
			pdf.CellFormat(textW, lineH, code, "", 0, "L", false, 0, "")
		}
		return codeW
	}
	sizePt := heightMM * 0.7
	pdf.SetFont("Helvetica", "B", sizePt)
	for pdf.GetStringWidth(second) > textW && sizePt > 4 {
		sizePt -= 0.5
		pdf.SetFontSize(sizePt)
	}
	sizeH := sizePt * 0.3528
	used := math.Max(codeW, pdf.GetStringWidth(second))
	if dry {
		return used
	}
	top := (heightMM - lineH - sizeH - 0.5) / 2
	pdf.SetFont("Helvetica", "B", codePt)
	pdf.SetXY(textX, top)
	pdf.CellFormat(textW, lineH, code, "", 0, "L", false, 0, "")
	pdf.SetFont("Helvetica", "B", sizePt)
	pdf.SetXY(textX, top+lineH+0.5)
	pdf.CellFormat(textW, sizeH, second, "", 0, "L", false, 0, "")
	return used
}

// drawTagLines stacks up to three short lines (metal weights) in the space between textX and right,
// in one font size that fits them all: about 8 pt for three lines on a 12 mm tag.
func drawTagLines(pdf *fpdf.Fpdf, lines []string, textX, right, heightMM float64) {
	sizeTagLines(pdf, lines, textX, right, heightMM, false)
}

// sizeTagLines lays the lines out as drawTagLines does, drawing them unless dry, and returns the
// width they take.
func sizeTagLines(pdf *fpdf.Fpdf, lines []string, textX, right, heightMM float64, dry bool) float64 {
	if len(lines) == 0 {
		return 0
	}
	textW := right - textX
	usable := heightMM - 2*tagMarginMM
	gap := 0.3
	pt := (usable - gap*float64(len(lines)-1)) / float64(len(lines)) / 0.3528 / 1.05
	if pt > heightMM*0.9 {
		pt = heightMM * 0.9
	}
	pdf.SetFont("Helvetica", "B", pt)
	for _, l := range lines {
		for pdf.GetStringWidth(l) > textW && pt > 4 {
			pt -= 0.25
			pdf.SetFontSize(pt)
		}
	}
	used := 0.0
	for _, l := range lines {
		used = math.Max(used, pdf.GetStringWidth(l))
	}
	if dry {
		return used
	}
	lineH := pt * 0.3528 * 1.05
	top := (heightMM - lineH*float64(len(lines)) - gap*float64(len(lines)-1)) / 2
	for i, l := range lines {
		pdf.SetXY(textX, top+float64(i)*(lineH+gap))
		pdf.CellFormat(textW, lineH, l, "", 0, "L", false, 0, "")
	}
	return used
}

// weightLine reads "22KY 4.200g  18KY 3.600g" (gross weights); a design with no weights says so rather
// than print nothing, and a metal whose gross weight is unknown (stone data missing) prints a dash.
func weightLine(ws []service.TagWeight) string {
	if len(ws) == 0 {
		return "No weight yet"
	}
	out := ""
	for i, w := range ws {
		if i > 0 {
			out += "  "
		}
		g := w.GrossG + "g"
		if w.GrossG == "" {
			g = "-"
		}
		out += w.Metal + " " + g
	}
	return out
}
