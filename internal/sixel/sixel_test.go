package sixel

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

// solidImage returns a size x size image filled with c.
func solidImage(size int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func TestEncodeBasic(t *testing.T) {
	img := solidImage(8, color.NRGBA{R: 255, A: 255})
	seq, cols, rows, err := Encode(img, Options{MaxCols: 10, MaxRows: 5, CellWidth: 4, CellHeight: 4})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.HasPrefix(seq, "\x1bPq") {
		t.Fatalf("output does not start with sixel DCS: %q", seq[:minInt(16, len(seq))])
	}
	if !strings.HasSuffix(seq, "\x1b\\") {
		t.Fatalf("output does not end with ST")
	}
	// The image is scaled to 20x20 px (scale 2.5), so 5x5 cells at 4x4 px.
	if cols != 5 || rows != 5 {
		t.Fatalf("used cells = %dx%d, want 5x5", cols, rows)
	}
	// Solid red is exactly palette entry 5,5,5 -> #180;2;100;0;0.
	if !strings.Contains(seq, "#180;2;100;0;0") {
		t.Fatalf("missing red palette definition: %q", seq)
	}
}

func TestEncodeTransparentUsesBackground(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4)) // fully transparent
	seq, _, _, err := Encode(img, Options{MaxCols: 2, MaxRows: 1, CellWidth: 4, CellHeight: 4})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	// Transparent pixels are flattened over white: palette entry 0,0,0? White
	// is 6*6*6-1 = 215 with levels 255,255,255 -> 100;100;100.
	if !strings.Contains(seq, "100;100;100") {
		t.Fatalf("missing white background palette entry: %q", seq)
	}
}

func TestEncodeDefaultsAndErrors(t *testing.T) {
	if _, _, _, err := Encode(nil, Options{}); err == nil {
		t.Fatal("nil image should fail")
	}
	empty := image.NewNRGBA(image.Rect(0, 0, 0, 0))
	if _, _, _, err := Encode(empty, Options{}); err == nil {
		t.Fatal("empty image should fail")
	}
	img := solidImage(4, color.NRGBA{G: 255, A: 255})
	seq, cols, rows, err := Encode(img, Options{}) // defaults
	if err != nil {
		t.Fatalf("Encode with defaults: %v", err)
	}
	if cols <= 0 || rows <= 0 || seq == "" {
		t.Fatalf("unexpected defaults result: cols=%d rows=%d len=%d", cols, rows, len(seq))
	}
}

func TestEncodeRunLength(t *testing.T) {
	img := solidImage(4, color.NRGBA{B: 255, A: 255})
	seq, _, _, err := Encode(img, Options{MaxCols: 8, MaxRows: 8})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(seq, "!") {
		t.Fatalf("expected run-length repeats in sixel data: %q", seq)
	}
}
