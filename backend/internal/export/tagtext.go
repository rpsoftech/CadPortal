package export

import (
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Tag text is drawn as filled outlines, like the QR code, not as PDF text. Thermal label printer
// drivers (the owner's Honeywell PC42t on Windows, Dec 2026) can swap PDF text for a printer font or
// drop it, which printed the QR code alone. Outlines print wherever the QR code prints.

const tagEm = 1000 // glyphs are loaded at 1000 units per em, then scaled to the point size

var (
	tagFontOnce sync.Once
	tagFont     *sfnt.Font
	tagFontErr  error
)

func boldFont() (*sfnt.Font, error) {
	tagFontOnce.Do(func() { tagFont, tagFontErr = sfnt.Parse(gobold.TTF) })
	return tagFont, tagFontErr
}

// vecGlyphs maps s to the font's glyphs with each glyph's offset from the start, in font units.
func vecGlyphs(f *sfnt.Font, buf *sfnt.Buffer, s string) (idx []sfnt.GlyphIndex, offs []float64, width float64) {
	ppem := fixed.I(tagEm)
	prev := sfnt.GlyphIndex(0)
	for i, r := range s {
		g, err := f.GlyphIndex(buf, r)
		if err != nil {
			g = 0
		}
		if i > 0 && prev != 0 && g != 0 {
			if k, err := f.Kern(buf, prev, g, ppem, font.HintingNone); err == nil {
				width += float64(k) / 64
			}
		}
		idx = append(idx, g)
		offs = append(offs, width)
		if adv, err := f.GlyphAdvance(buf, g, ppem, font.HintingNone); err == nil {
			width += float64(adv) / 64
		}
		prev = g
	}
	return idx, offs, width
}

// vecTextWidth is s's width in mm at pt points.
func vecTextWidth(s string, pt float64) float64 {
	f, err := boldFont()
	if err != nil {
		return 0
	}
	var buf sfnt.Buffer
	_, _, w := vecGlyphs(f, &buf, s)
	return w * pt * ptToMM / tagEm
}

// vecCapHeight is the height of a capital letter in mm at pt points.
func vecCapHeight(pt float64) float64 { return 0.72 * pt * ptToMM }

const ptToMM = 0.3528

// tagTextSeen, when set (tests), is told each piece of text a tag draws, since outlines leave no
// text in the PDF to look for.
var tagTextSeen func(string)

// pather takes glyph outlines in tag mm (y down).
type pather interface {
	moveTo(x, y float64)
	lineTo(x, y float64)
	cubeTo(c0x, c0y, c1x, c1y, x, y float64)
	closePath()
	fill() // fills the outlines given since the last fill, in black
}

// outlineText sends s's outlines, baseline at (x, baseline) in mm at pt points, to p.
func outlineText(p pather, s string, x, baseline, pt float64) error {
	if tagTextSeen != nil {
		tagTextSeen(s)
	}
	f, err := boldFont()
	if err != nil {
		return err
	}
	var buf sfnt.Buffer
	idx, offs, _ := vecGlyphs(f, &buf, s)
	scale := pt * ptToMM / tagEm
	for i, g := range idx {
		segs, err := f.LoadGlyph(&buf, g, fixed.I(tagEm), nil)
		if err != nil || len(segs) == 0 {
			continue
		}
		ox := x + offs[i]*scale
		at := func(q fixed.Point26_6) (float64, float64) {
			return ox + float64(q.X)/64*scale, baseline + float64(q.Y)/64*scale
		}
		open := false
		var curX, curY float64
		for _, sg := range segs {
			switch sg.Op {
			case sfnt.SegmentOpMoveTo:
				if open {
					p.closePath()
				}
				curX, curY = at(sg.Args[0])
				p.moveTo(curX, curY)
				open = true
			case sfnt.SegmentOpLineTo:
				curX, curY = at(sg.Args[0])
				p.lineTo(curX, curY)
			case sfnt.SegmentOpQuadTo:
				// Written as the same cubic curve (fpdf's CurveTo is not a true quadratic curve).
				qx, qy := at(sg.Args[0])
				x1, y1 := at(sg.Args[1])
				p.cubeTo(curX+2*(qx-curX)/3, curY+2*(qy-curY)/3, x1+2*(qx-x1)/3, y1+2*(qy-y1)/3, x1, y1)
				curX, curY = x1, y1
			case sfnt.SegmentOpCubeTo:
				c0x, c0y := at(sg.Args[0])
				c1x, c1y := at(sg.Args[1])
				curX, curY = at(sg.Args[2])
				p.cubeTo(c0x, c0y, c1x, c1y, curX, curY)
			}
		}
		if open {
			p.closePath()
			p.fill()
		}
	}
	return nil
}

// fitPt shrinks pt by steps until s fits in w mm, not below min.
func fitPt(s string, pt, w, step, min float64) float64 {
	for vecTextWidth(s, pt) > w && pt > min {
		pt -= step
	}
	return pt
}
