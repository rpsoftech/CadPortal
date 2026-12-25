package export

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/vector"
)

// A tagCanvas is where a tag is drawn, in mm from the tag's top left: a PDF page, or a picture with
// one pixel per printer dot. Both move everything by the print shift and can turn the tag round
// (180 degrees) for a printer that prints it upside down.
type tagCanvas interface {
	rect(x, y, w, h float64) // a filled black box
	text(s string, x, baseline, pt float64)
}

// tagPlace maps tag mm to where it lands after the shift and the turn.
type tagPlace struct {
	w, h, dx, dy float64
	flip         bool
}

func (t tagPlace) pt(x, y float64) (float64, float64) {
	x, y = x+t.dx, y+t.dy
	if t.flip {
		return t.w - x, t.h - y
	}
	return x, y
}

func (t tagPlace) box(x, y, w, h float64) (float64, float64, float64, float64) {
	x0, y0 := t.pt(x, y)
	x1, y1 := t.pt(x+w, y+h)
	return math.Min(x0, x1), math.Min(y0, y1), math.Abs(x1 - x0), math.Abs(y1 - y0)
}

type pdfCanvas struct {
	pdf *fpdf.Fpdf
	tagPlace
}

func (c *pdfCanvas) rect(x, y, w, h float64) {
	c.pdf.SetFillColor(0, 0, 0)
	bx, by, bw, bh := c.box(x, y, w, h)
	c.pdf.Rect(bx, by, bw, bh, "F")
}

func (c *pdfCanvas) text(s string, x, baseline, pt float64) {
	c.pdf.SetFillColor(0, 0, 0)
	if err := outlineText(c, s, x, baseline, pt); err != nil {
		c.pdf.SetError(err)
	}
}

func (c *pdfCanvas) moveTo(x, y float64) { c.pdf.MoveTo(c.pt(x, y)) }
func (c *pdfCanvas) lineTo(x, y float64) { c.pdf.LineTo(c.pt(x, y)) }
func (c *pdfCanvas) cubeTo(c0x, c0y, c1x, c1y, x, y float64) {
	a, b := c.pt(c0x, c0y)
	d, e := c.pt(c1x, c1y)
	f, g := c.pt(x, y)
	c.pdf.CurveBezierCubicTo(a, b, d, e, f, g)
}
func (c *pdfCanvas) closePath() { c.pdf.ClosePath() }
func (c *pdfCanvas) fill()      { c.pdf.DrawPath("F") }

// imgCanvas draws into a picture at the printer's 203 dpi; anything grey becomes black or white.
type imgCanvas struct {
	tagPlace
	ink  *image.Alpha
	rast *vector.Rasterizer
}

func tagDots(mm float64) int { return int(math.Round(mm / printerDotMM)) }

func newImgCanvas(sz TagSize, opts TagOptions) *imgCanvas {
	w, h := tagDots(sz.WidthMM), tagDots(sz.HeightMM)
	return &imgCanvas{
		tagPlace: tagPlace{w: sz.WidthMM, h: sz.HeightMM, dx: opts.ShiftX, dy: opts.ShiftY, flip: opts.Flip},
		ink:      image.NewAlpha(image.Rect(0, 0, w, h)),
		rast:     vector.NewRasterizer(w, h),
	}
}

func (c *imgCanvas) rect(x, y, w, h float64) {
	bx, by, bw, bh := c.box(x, y, w, h)
	r := image.Rect(tagDots(bx), tagDots(by), tagDots(bx+bw), tagDots(by+bh)).Intersect(c.ink.Bounds())
	draw.Draw(c.ink, r, image.Opaque, image.Point{}, draw.Src)
}

func (c *imgCanvas) text(s string, x, baseline, pt float64) { _ = outlineText(c, s, x, baseline, pt) }

func (c *imgCanvas) dots(x, y float64) (float32, float32) {
	px, py := c.pt(x, y)
	return float32(px / printerDotMM), float32(py / printerDotMM)
}
func (c *imgCanvas) moveTo(x, y float64) { c.rast.MoveTo(c.dots(x, y)) }
func (c *imgCanvas) lineTo(x, y float64) { c.rast.LineTo(c.dots(x, y)) }
func (c *imgCanvas) cubeTo(c0x, c0y, c1x, c1y, x, y float64) {
	a, b := c.dots(c0x, c0y)
	d, e := c.dots(c1x, c1y)
	f, g := c.dots(x, y)
	c.rast.CubeTo(a, b, d, e, f, g)
}
func (c *imgCanvas) closePath() { c.rast.ClosePath() }
func (c *imgCanvas) fill() {
	glyph := image.NewAlpha(c.ink.Bounds())
	c.rast.Draw(glyph, glyph.Bounds(), image.Opaque, image.Point{})
	for i, a := range glyph.Pix {
		if a > c.ink.Pix[i] {
			c.ink.Pix[i] = a
		}
	}
	c.rast.Reset(c.ink.Bounds().Dx(), c.ink.Bounds().Dy())
}

// bitmap is the tag as a 1-bit picture: white paper, black print, nothing grey.
func (c *imgCanvas) bitmap() *image.Paletted {
	b := c.ink.Bounds()
	out := image.NewPaletted(b, color.Palette{color.White, color.Black})
	for i, a := range c.ink.Pix {
		if a >= 128 {
			out.Pix[i] = 1
		}
	}
	return out
}
