package export

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/png"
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
	// FoldHalfMM is each printed half of the owner's folding tag (Dec 2026): 27.7 mm, then 27.7 mm,
	// then a blank tail of the rest (25.6 mm on an 81 mm tag).
	FoldHalfMM      = 27.7
	tagQuietModules = 2 // a narrow quiet zone: the tag is only 12 mm tall
	printerDotMM    = 25.4 / 203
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

// TagOutput is how tags come out: a PDF with outlines (the default), a PDF whose pages are 1-bit
// pictures at the printer's 203 dpi, or a zip of those pictures as PNG files.
type TagOutput string

const (
	TagOutputPDF      TagOutput = "pdf"
	TagOutputImagePDF TagOutput = "image"
	TagOutputPNG      TagOutput = "png"
)

// TagOptions says how to print tags. ShiftX and ShiftY (mm, right and down; negative moves left and
// up) move everything on the tag, for a printer that prints off from where it should; Flip turns the
// tag round (180 degrees) for one that prints it upside down. HalfMM is each folding half's length
// (0: FoldHalfMM).
type TagOptions struct {
	Size           TagSize
	Weights        bool
	Folded         bool
	Output         TagOutput
	ShiftX, ShiftY float64
	Flip           bool
	HalfMM         float64
}

func (o TagOptions) half() float64 {
	if o.HalfMM == 0 {
		return FoldHalfMM
	}
	return o.HalfMM
}

// MaxTagShiftMM bounds the print shift.
const MaxTagShiftMM = 20.0

// RenderItemTags draws one tag per page. With weights, the second line holds the gross weight in
// each metal instead of the size. With folded, the tag folds in half (the owner's tags, Dec 2026):
// both halves get the QR code and the code; an item tag prints the same on both halves (with the
// size), a weight tag adds two metal weights at most on the back half. Each half is
// FoldHalfMM long; the rest of the tag is a blank tail. Nothing crosses the fold, which is marked with
// short ticks. Both halves read the right way up when the tag is turned over sideways.
func RenderItemTags(items []service.TagItem, size TagSize, weights, folded bool) ([]byte, error) {
	out, _, err := RenderTags(items, TagOptions{Size: size, Weights: weights, Folded: folded})
	return out, err
}

// RenderTags draws the tags as opts says and returns the file with its content type.
func RenderTags(items []service.TagItem, opts TagOptions) ([]byte, string, error) {
	sz, err := opts.check()
	if err != nil {
		return nil, "", err
	}
	draw := func(cv tagCanvas, it service.TagItem) error {
		return drawTag(cv, it, sz, opts.Weights, opts.Folded, opts.half())
	}
	return renderPages(items, sz, opts, draw)
}

// RenderTestTag prints one test label: a box round the edge, a tick every 10 mm, the fold marks and
// the label size, to check how the printer lines up with the label before printing tags.
func RenderTestTag(opts TagOptions) ([]byte, string, error) {
	sz, err := opts.check()
	if err != nil {
		return nil, "", err
	}
	draw := func(cv tagCanvas, _ service.TagItem) error {
		w, h, t := sz.WidthMM, sz.HeightMM, 0.3
		cv.rect(0, 0, w, t)
		cv.rect(0, h-t, w, t)
		cv.rect(0, 0, t, h)
		cv.rect(w-t, 0, t, h)
		for x := 10.0; x < w; x += 10 {
			cv.rect(x-0.15, 0, 0.3, 2)
			cv.rect(x-0.15, h-2, 0.3, 2)
		}
		for _, x := range []float64{opts.half(), 2 * opts.half()} {
			if x < w {
				cv.rect(x-0.25, 0, 0.5, h)
			}
		}
		label := fmt.Sprintf("TEST %g x %g mm", w, h)
		pt := fitPt(label, h*0.7, opts.half()-4, 0.5, 5)
		cv.text(label, 2, (h+vecCapHeight(pt))/2, pt)
		return nil
	}
	return renderPages([]service.TagItem{{}}, sz, opts, draw)
}

func (o TagOptions) check() (TagSize, error) {
	sz, err := o.Size.normalized()
	if err != nil {
		return sz, err
	}
	if o.HalfMM != 0 && (o.HalfMM < 10 || o.HalfMM > 60) {
		return sz, fmt.Errorf("each folding half must be 10 to 60 mm long")
	}
	if o.Folded && sz.WidthMM < 2*o.half() {
		return sz, fmt.Errorf("a folded tag must be at least %.1f mm long (two halves of %.1f mm)", 2*o.half(), o.half())
	}
	if math.Abs(o.ShiftX) > MaxTagShiftMM || math.Abs(o.ShiftY) > MaxTagShiftMM {
		return sz, fmt.Errorf("the print shift must be within %g mm", MaxTagShiftMM)
	}
	switch o.Output {
	case "", TagOutputPDF, TagOutputImagePDF, TagOutputPNG:
	default:
		return sz, fmt.Errorf("output is pdf, image or png")
	}
	return sz, nil
}

func renderPages(items []service.TagItem, sz TagSize, opts TagOptions, draw func(tagCanvas, service.TagItem) error) ([]byte, string, error) {
	if opts.Output == TagOutputPNG {
		return renderPNGZip(items, sz, opts, draw)
	}
	orient := "P" // fpdf takes a custom size as width x height in portrait; "L" would swap them
	pdf := fpdf.NewCustom(&fpdf.InitType{
		OrientationStr: orient, UnitStr: "mm", Size: fpdf.SizeType{Wd: sz.WidthMM, Ht: sz.HeightMM},
	})
	pdf.SetCompression(compress)
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle("Item tags", false)
	for i, it := range items {
		pdf.AddPageFormat(orient, fpdf.SizeType{Wd: sz.WidthMM, Ht: sz.HeightMM})
		if opts.Output == TagOutputImagePDF {
			img, err := tagBitmap(it, sz, opts, draw)
			if err != nil {
				return nil, "", err
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				return nil, "", err
			}
			name := fmt.Sprintf("tag%d", i)
			pdf.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: "PNG"}, &buf)
			pdf.ImageOptions(name, 0, 0, sz.WidthMM, sz.HeightMM, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
			continue
		}
		place := tagPlace{w: sz.WidthMM, h: sz.HeightMM, dx: opts.ShiftX, dy: opts.ShiftY, flip: opts.Flip}
		if err := draw(&pdfCanvas{pdf: pdf, tagPlace: place}, it); err != nil {
			return nil, "", err
		}
	}
	out, err := output(pdf)
	return out, "application/pdf", err
}

// tagBitmap draws one tag into a black-and-white picture with one pixel per printer dot.
func tagBitmap(it service.TagItem, sz TagSize, opts TagOptions, draw func(tagCanvas, service.TagItem) error) (*image.Paletted, error) {
	cv := newImgCanvas(sz, opts)
	if err := draw(cv, it); err != nil {
		return nil, err
	}
	return cv.bitmap(), nil
}

func renderPNGZip(items []service.TagItem, sz TagSize, opts TagOptions, draw func(tagCanvas, service.TagItem) error) ([]byte, string, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	used := map[string]int{}
	for _, it := range items {
		img, err := tagBitmap(it, sz, opts, draw)
		if err != nil {
			return nil, "", err
		}
		base := safeTagFileName(it.Code)
		used[base]++
		name := base + ".png"
		if n := used[base]; n > 1 {
			name = fmt.Sprintf("%s_%d.png", base, n)
		}
		w, err := zw.Create(name)
		if err != nil {
			return nil, "", err
		}
		if err := png.Encode(w, img); err != nil {
			return nil, "", err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "application/zip", nil
}

func safeTagFileName(code string) string {
	out := make([]rune, 0, len(code))
	for _, r := range code {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			out = append(out, r)
		default:
			out = append(out, '_')
		}
	}
	if len(out) == 0 {
		return "tag"
	}
	return string(out)
}

// drawTag lays one tag out on a canvas.
func drawTag(cv tagCanvas, it service.TagItem, sz TagSize, weights, folded bool, half float64) error {
	code := it.Code
	if !folded {
		qrEnd, err := drawTagQR(cv, it.Code, 0, sz.HeightMM)
		if err != nil {
			return err
		}
		second := ""
		if it.Size != "" {
			second = "Size " + it.Size
		}
		if weights {
			second = weightLine(it.Weights)
		}
		drawTagText(cv, code, []string{second}, qrEnd+1.5, sz.WidthMM-tagMarginMM, sz.HeightMM)
		return nil
	}
	// Front half: QR and the code (with the size on an item tag, as on the back).
	qrEnd, err := drawTagQR(cv, it.Code, 0, sz.HeightMM)
	if err != nil {
		return err
	}
	var front []string
	if !weights && it.Size != "" {
		front = []string{"Size " + it.Size}
	}
	drawTagText(cv, code, front, qrEnd+1.0, half-tagMarginMM, sz.HeightMM)
	// Back half: QR again and the code, then the size or the weights (two at most fit).
	qrEnd, err = drawTagQR(cv, it.Code, half, sz.HeightMM)
	if err != nil {
		return err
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
			lines = append(lines, w.Metal+" "+g)
		}
		drawTagLines(cv, append([]string{code}, lines...), qrEnd+1.0, 2*half-tagMarginMM, sz.HeightMM)
	} else {
		if it.Size != "" {
			lines = []string{"Size " + it.Size}
		}
		drawTagText(cv, code, lines, qrEnd+1.0, 2*half-tagMarginMM, sz.HeightMM)
	}
	// Ticks at the fold and where the tail starts, clear of the print.
	for _, x := range []float64{half, 2 * half} {
		cv.rect(x-0.1, 0, 0.2, 0.8)
		cv.rect(x-0.1, sz.HeightMM-0.8, 0.2, 0.8)
	}
	return nil
}

// drawTagQR draws the code's QR code at the left of a tag (or of a half starting at x0), as tall as
// the tag allows, and returns where it ends.
func drawTagQR(cv tagCanvas, code string, x0, heightMM float64) (float64, error) {
	box := heightMM - 2*tagMarginMM // the QR code with its quiet zone, a square as tall as the tag allows
	// Medium error correction keeps the modules as large as possible on a small tag.
	bc, err := qr.Encode(code, qr.M, qr.Auto)
	if err != nil {
		return 0, fmt.Errorf("qr code for %s: %w", code, err)
	}
	n := bc.Bounds().Dx()
	mod := box / float64(n+2*tagQuietModules)
	// Whole dots of a 203 dpi printer (the PC42t), so every module prints the same width.
	if d := math.Floor(mod / printerDotMM); d >= 2 {
		mod = d * printerDotMM
	}
	snap := func(v float64) float64 { return math.Round(v/printerDotMM) * printerDotMM }
	ox, oy := snap(x0+tagMarginMM+tagQuietModules*mod), snap(tagMarginMM+tagQuietModules*mod)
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
			cv.rect(ox+float64(start)*mod, oy+float64(y)*mod, float64(x-start)*mod, mod)
		}
	}
	return x0 + tagMarginMM + box, nil
}

// drawTagText writes the code as large as fits between textX and right, with optional smaller
// lines under it, centred on the tag's height. All of it is bold black outlines (see tagtext.go).
func drawTagText(cv tagCanvas, code string, more []string, textX, right, heightMM float64) {
	textW := right - textX
	second := ""
	if len(more) > 0 {
		second = more[0]
	}
	codePt := heightMM * 1.6 // about 19 pt on a 12 mm tag
	if second != "" {
		codePt = heightMM * 1.15
	}
	codePt = fitPt(code, codePt, textW, 0.5, 5)
	codeH := vecCapHeight(codePt)
	if second == "" {
		cv.text(code, textX, (heightMM+codeH)/2, codePt)
		return
	}
	// The size line never prints larger than the code above it.
	sizePt := fitPt(second, math.Min(heightMM*0.7, codePt*0.85), textW, 0.5, 5)
	sizeH := vecCapHeight(sizePt)
	gap := 1.2
	top := (heightMM - codeH - gap - sizeH) / 2
	cv.text(code, textX, top+codeH, codePt)
	cv.text(second, textX, top+codeH+gap+sizeH, sizePt)
}

// drawTagLines stacks up to three short lines (the code and two metal weights) in the space between
// textX and right, in one font size that fits them all: about 8 pt for three lines on a 12 mm tag.
func drawTagLines(cv tagCanvas, lines []string, textX, right, heightMM float64) {
	if len(lines) == 0 {
		return
	}
	textW := right - textX
	usable := heightMM - 2*tagMarginMM
	gap := 0.3
	pt := (usable - gap*float64(len(lines)-1)) / float64(len(lines)) / ptToMM / 1.05
	if pt > heightMM*0.9 {
		pt = heightMM * 0.9
	}
	for _, l := range lines {
		pt = fitPt(l, pt, textW, 0.25, 5)
	}
	lineH := pt * ptToMM * 1.05
	top := (heightMM - lineH*float64(len(lines)) - gap*float64(len(lines)-1)) / 2
	for i, l := range lines {
		cv.text(l, textX, top+float64(i)*(lineH+gap)+0.8*lineH, pt)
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
