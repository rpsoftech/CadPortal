package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color/palette"
	"image/gif"
	"testing"
)

func TestBrandPNGRefuses(t *testing.T) {
	var g bytes.Buffer
	if err := gif.Encode(&g, image.NewPaletted(image.Rect(0, 0, 9, 9), palette.Plan9), nil); err != nil {
		t.Fatal(err)
	}
	// A PNG header alone that claims 2^31-1 pixels each way.
	head := append([]byte("IHDR"), 0x7f, 0xff, 0xff, 0xff, 0x7f, 0xff, 0xff, 0xff, 8, 6, 0, 0, 0)
	huge := append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0d"), head...)
	huge = binary.BigEndian.AppendUint32(huge, crc32.ChecksumIEEE(head))
	for name, data := range map[string][]byte{"a GIF": g.Bytes(), "a huge picture": huge, "text": []byte("<svg>"), "nothing": nil} {
		if _, _, _, err := BrandPNG(data, 100); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if !tooManyPixels(image.Config{Width: 1 << 30, Height: 1 << 30}) || tooManyPixels(image.Config{Width: 10_000, Height: 5_000}) {
		t.Error("the pixel limit is wrong")
	}
}
