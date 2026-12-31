package media

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	xdraw "golang.org/x/image/draw"
)

// BrandPNG reads a logo (PNG, JPEG or WebP) and returns it as a plain 8-bit PNG no larger than maxSide,
// which every browser and the PDF writer can draw. width and height are the size of the picture given.
func BrandPNG(data []byte, maxSide int) (out []byte, width, height int, err error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	known := format == "png" || format == "jpeg" || format == "webp"
	if err != nil || !known || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, 0, 0, errors.New("the picture must be a PNG, JPEG or WebP image")
	}
	if tooManyPixels(cfg) {
		return nil, 0, 0, errors.New("the picture has too many pixels")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, errors.New("the picture cannot be read")
	}
	b := img.Bounds()
	scale := math.Min(1, float64(maxSide)/float64(max(b.Dx(), b.Dy())))
	w := max(1, int(math.Round(float64(b.Dx())*scale)))
	h := max(1, int(math.Round(float64(b.Dy())*scale)))
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	out, err = encodePNG(dst)
	return out, cfg.Width, cfg.Height, err
}

// tooManyPixels divides instead of multiplying: the product of two crafted sizes can overflow an int.
func tooManyPixels(cfg image.Config) bool { return cfg.Width > MaxPixels/cfg.Height }

// AppIcon draws a picture in the middle of a filled square, share (0..1) of its side. Phones cut the
// corners off some icons, which is why those need room around the picture.
func AppIcon(src []byte, side int, share float64, background color.Color) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	scale := float64(side) * share / float64(max(b.Dx(), b.Dy()))
	w, h := max(1, int(math.Round(float64(b.Dx())*scale))), max(1, int(math.Round(float64(b.Dy())*scale)))
	x, y := (side-w)/2, (side-h)/2
	dst := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(background), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, image.Rect(x, y, x+w, y+h), img, b, xdraw.Over, nil)
	return encodePNG(dst)
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}
