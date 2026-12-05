package sixel

import (
	"image"
	"image/color"
	"regexp"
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

func TestEncodeNativeKeepsColors(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	img.SetNRGBA(1, 0, color.NRGBA{G: 255, A: 255})
	img.SetNRGBA(2, 0, color.NRGBA{B: 255, A: 255})
	img.SetNRGBA(3, 0, color.NRGBA{R: 123, G: 45, B: 67, A: 255})
	seq, err := EncodeNative(img, color.Black)
	if err != nil {
		t.Fatalf("EncodeNative: %v", err)
	}
	// 100%, 18% and 48% are the rounded sixel percentages of the source colors.
	for _, want := range []string{";2;100;0;0", ";2;0;100;0", ";2;0;0;100"} {
		if !strings.Contains(seq, want) {
			t.Fatalf("missing exact palette entry %q in %q", want, seq)
		}
	}
	if !strings.Contains(seq, ";2;48;18;26") {
		t.Fatalf("123/45/67 was shifted by quantization: %q", seq)
	}
}

func TestEncodeNativePaletteLimit(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x * 8), G: uint8(y * 8), B: uint8((x + y) * 4), A: 255,
			})
		}
	}
	seq, err := EncodeNative(img, color.Black)
	if err != nil {
		t.Fatalf("EncodeNative: %v", err)
	}
	defs := regexp.MustCompile(`#\d+;2;`).FindAllString(seq, -1)
	if len(defs) == 0 {
		t.Fatal("no palette registers emitted")
	}
	if len(defs) > 256 {
		t.Fatalf("emitted %d color registers, want <= 256", len(defs))
	}
}

func TestEncodeColorLinePadsColumns(t *testing.T) {
	mask := make([]byte, 10)
	mask[9] = 1 // one pixel set in the last column
	var b strings.Builder
	encodeColorLine(&b, 7, mask, 9, 9)
	got := b.String()
	// 9 empty columns must be emitted before the pixel, otherwise the colour
	// would be shifted nine columns to the left.
	if !strings.HasPrefix(got, "#7!9?@$") {
		t.Fatalf("color line = %q, want leading padding then the pixel", got)
	}
}
