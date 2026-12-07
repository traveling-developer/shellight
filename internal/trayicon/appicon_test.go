package trayicon

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestAppIcon(t *testing.T) {
	const size = 256
	img, err := png.Decode(bytes.NewReader(AppIcon(size)))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Size(); got != image.Pt(size, size) {
		t.Fatalf("size %v, want %dx%d", got, size, size)
	}
	// Points on a 1024 canvas, scaled to size.
	at := func(x, y int) (RGB, uint32) {
		r, g, b, a := img.At(x*size/1024, y*size/1024).RGBA()
		return RGB{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}, a >> 8
	}
	for _, tc := range []struct {
		name string
		x, y int
		want RGB
	}{
		{"plate", 512, 800, appPlate},
		{"frame", 500, 320, appGlyph},
		{"dot", 683, 627, appDot},
		{"gap between dot and frame", 725, 520, appPlate},
	} {
		c, a := at(tc.x, tc.y)
		if a != 0xff || c != tc.want {
			t.Errorf("%s at %d,%d = %v alpha %d, want opaque %v", tc.name, tc.x, tc.y, c, a, tc.want)
		}
	}
	// Margin and the plate's rounded corner stay transparent.
	for _, p := range []image.Point{{40, 512}, {120, 120}} {
		if _, a := at(p.X, p.Y); a != 0 {
			t.Errorf("alpha at %v = %d, want 0", p, a)
		}
	}
}
