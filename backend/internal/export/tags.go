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
	tagQuietModules    = 2 // a narrow quiet zone: the tag is only 12 mm tall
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
// each metal instead of the size.
func RenderItemTags(items []service.TagItem, size TagSize, weights bool) ([]byte, error) {
	sz, err := size.normalized()
	if err != nil {
		return nil, err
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

	box := sz.HeightMM - 2*tagMarginMM // the QR code with its quiet zone, a square as tall as the tag allows
	for _, it := range items {
		pdf.AddPageFormat(orient, fpdf.SizeType{Wd: sz.WidthMM, Ht: sz.HeightMM})
		// Medium error correction keeps the modules as large as possible on a small tag.
		bc, err := qr.Encode(it.Code, qr.M, qr.Auto)
		if err != nil {
			return nil, fmt.Errorf("qr code for %s: %w", it.Code, err)
		}
		n := bc.Bounds().Dx()
		mod := box / float64(n+2*tagQuietModules)
		ox, oy := tagMarginMM+tagQuietModules*mod, tagMarginMM+tagQuietModules*mod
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

		// The code, as large as fits; the size on a second line when there is one.
		textX := tagMarginMM + box + 1.5
		textW := sz.WidthMM - textX - tagMarginMM
		code := tr(it.Code)
		second := ""
		if it.Size != "" {
			second = "Size " + it.Size
		}
		if weights {
			second = weightLine(it.Weights)
		}
		codePt := sz.HeightMM * 1.6 // about 19 pt on a 12 mm tag
		if second != "" {
			codePt = sz.HeightMM * 1.15
		}
		pdf.SetFont("Helvetica", "B", codePt)
		for pdf.GetStringWidth(code) > textW && codePt > 5 {
			codePt -= 0.5
			pdf.SetFontSize(codePt)
		}
		lineH := codePt * 0.3528 // points to mm
		if second == "" {
			pdf.SetXY(textX, (sz.HeightMM-lineH)/2)
			pdf.CellFormat(textW, lineH, code, "", 0, "L", false, 0, "")
			continue
		}
		sizePt := sz.HeightMM * 0.7
		sizeText := tr(second)
		pdf.SetFont("Helvetica", "", sizePt)
		for pdf.GetStringWidth(sizeText) > textW && sizePt > 4 {
			sizePt -= 0.5
			pdf.SetFontSize(sizePt)
		}
		sizeH := sizePt * 0.3528
		top := (sz.HeightMM - lineH - sizeH - 0.5) / 2
		pdf.SetFont("Helvetica", "B", codePt)
		pdf.SetXY(textX, top)
		pdf.CellFormat(textW, lineH, code, "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", sizePt)
		pdf.SetXY(textX, top+lineH+0.5)
		pdf.CellFormat(textW, sizeH, sizeText, "", 0, "L", false, 0, "")
	}
	return output(pdf)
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
