package trayicon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
)

// App icon colours, as in the notification cards of the design
// (docs/design/V2-Settings.dc.html).
var (
	appPlate = RGB{0x1c, 0x1e, 0x1a} // dark rounded square
	appGlyph = RGB{0xff, 0xff, 0xff}
	appDot   = RGB{0xb8, 0xe6, 0x2a} // chartreuse
)

// App icon geometry on a 1024 px canvas, after the macOS icon grid: an
// 824 px rounded square with a 100 px margin.
const (
	appCanvas     = 1024.0
	plateMin      = 100.0
	plateMax      = 924.0
	plateRadius   = 185.0
	glyphScale    = 14.0 // tray canvas units to app icon pixels
	// glyphCentreAt is the centre of the badged glyph's bounding box in
	// tray canvas units (frame x 6..42, y 10..38, dot up to 44.5, 40.5);
	// it sits at the centre of the plate.
	glyphCentreAt = 25.25
)

// AppIcon returns the app icon as a size by size PNG: the badged tray glyph
// in white with a chartreuse dot on a dark rounded square.
func AppIcon(size int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const n = 4 // samples per axis
	k := appCanvas / float64(size)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var cover, r, g, b int
			for sy := 0; sy < n; sy++ {
				for sx := 0; sx < n; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/n) * k
					y := (float64(py) + (float64(sy)+0.5)/n) * k
					if roundRect(x, y, plateMin, plateMin, plateMax, plateMax, plateRadius) > 0 {
						continue
					}
					c := appPlate
					gx := (x-appCanvas/2)/glyphScale + glyphCentreAt
					gy := (y-appCanvas/2)/glyphScale + glyphCentreAt
					switch badgeAt(gx, gy) {
					case inFrame:
						c = appGlyph
					case inDot:
						c = appDot
					}
					cover++
					r += int(c.R)
					g += int(c.G)
					b += int(c.B)
				}
			}
			if cover > 0 {
				img.SetNRGBA(px, py, color.NRGBA{
					R: uint8(math.Round(float64(r) / float64(cover))),
					G: uint8(math.Round(float64(g) / float64(cover))),
					B: uint8(math.Round(float64(b) / float64(cover))),
					A: uint8(cover * 255 / (n * n)),
				})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err) // encoding an in-memory NRGBA cannot fail
	}
	return buf.Bytes()
}
