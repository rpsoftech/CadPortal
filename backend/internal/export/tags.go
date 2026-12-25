package export

import (
	"fmt"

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
	// FoldHalfMM is each printed half of the owner's folding tag (Dec 2026): 27.7 mm, then 27.7 mm,
	// then a blank tail of the rest (25.6 mm on an 81 mm tag).
	FoldHalfMM      = 27.7
	tagQuietModules = 2 // a narrow quiet zone: the tag is only 12 mm tall
)

// TagSize is the label size; zero values take the defaults. Kept within what a label printer takes.
type TagSize struct {
	WidthMM  float64
	HeightMM float64
}

func (t TagSize) normalized() (TagSize, error) {
	if t.WidthMM == 0 {
		t.WidthMM = DefaultTagWidthMM
	}
	if t.HeightMM == 0 {
		t.HeightMM = DefaultTagHeightMM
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
	if folded && sz.WidthMM < 2*FoldHalfMM {
		return nil, fmt.Errorf("a folded tag must be at least %.1f mm long (two halves of %.1f mm)", 2*FoldHalfMM, FoldHalfMM)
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
			continue
		}
		half := FoldHalfMM
		// Front half: QR and the code (with the size on an item tag, as on the back).
		qrEnd, err := drawTagQR(pdf, it.Code, 0, sz.HeightMM)
		if err != nil {
			return nil, err
		}
		var front []string
		if !weights && it.Size != "" {
			front = []string{tr("Size " + it.Size)}
		}
		drawTagText(pdf, code, front, qrEnd+1.0, half-tagMarginMM, sz.HeightMM)
		// Back half: QR again and the code, then the size or the weights (two at most fit).
		qrEnd, err = drawTagQR(pdf, it.Code, half, sz.HeightMM)
		if err != nil {
			return nil, err
		}
		var lines []string
		if weights {
			if len(it.Weights) == 0 {
				lines = []string{"No weight yet"}
			}
			for i, w := range it.Weights {
				if i == 2 {
					break
				}
				g := w.GrossG + "g"
				if w.GrossG == "" {
					g = "-"
				}
				lines = append(lines, tr(w.Metal+" "+g))
			}
			drawTagLines(pdf, append([]string{code}, lines...), qrEnd+1.0, 2*half-tagMarginMM, sz.HeightMM)
		} else {
			if it.Size != "" {
				lines = []string{tr("Size " + it.Size)}
			}
			drawTagText(pdf, code, lines, qrEnd+1.0, 2*half-tagMarginMM, sz.HeightMM)
		}
		// Ticks at the fold and where the tail starts, clear of the print.
		pdf.SetLineWidth(0.2)
		for _, x := range []float64{half, 2 * half} {
			pdf.Line(x, 0, x, 0.8)
			pdf.Line(x, sz.HeightMM-0.8, x, sz.HeightMM)
		}
	}
	return output(pdf)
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
	if second == "" {
		pdf.SetXY(textX, (heightMM-lineH)/2)
		pdf.CellFormat(textW, lineH, code, "", 0, "L", false, 0, "")
		return
	}
	sizePt := heightMM * 0.7
	pdf.SetFont("Helvetica", "", sizePt)
	for pdf.GetStringWidth(second) > textW && sizePt > 4 {
		sizePt -= 0.5
		pdf.SetFontSize(sizePt)
	}
	sizeH := sizePt * 0.3528
	top := (heightMM - lineH - sizeH - 0.5) / 2
	pdf.SetFont("Helvetica", "B", codePt)
	pdf.SetXY(textX, top)
	pdf.CellFormat(textW, lineH, code, "", 0, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", sizePt)
	pdf.SetXY(textX, top+lineH+0.5)
	pdf.CellFormat(textW, sizeH, second, "", 0, "L", false, 0, "")
}

// drawTagLines stacks up to three short lines (metal weights) in the space between textX and right,
// in one font size that fits them all: about 8 pt for three lines on a 12 mm tag.
func drawTagLines(pdf *fpdf.Fpdf, lines []string, textX, right, heightMM float64) {
	if len(lines) == 0 {
		return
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
	lineH := pt * 0.3528 * 1.05
	top := (heightMM - lineH*float64(len(lines)) - gap*float64(len(lines)-1)) / 2
	for i, l := range lines {
		pdf.SetXY(textX, top+float64(i)*(lineH+gap))
		pdf.CellFormat(textW, lineH, l, "", 0, "L", false, 0, "")
	}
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
