package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"testing"
)

// TestBuildICOStructure checks the generated ICO has one directory entry per
// requested size, valid offsets and a PNG-compressed 256x256 entry.
func TestBuildICOStructure(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	data, err := buildICO(src)
	if err != nil {
		t.Fatalf("buildICO: %v", err)
	}
	if got := binary.LittleEndian.Uint16(data[0:]); got != 0 {
		t.Fatalf("reserved = %d, want 0", got)
	}
	if got := binary.LittleEndian.Uint16(data[2:]); got != 1 {
		t.Fatalf("type = %d, want 1", got)
	}
	count := int(binary.LittleEndian.Uint16(data[4:]))
	if count != len(iconSizes) {
		t.Fatalf("count = %d, want %d", count, len(iconSizes))
	}
	for i, size := range iconSizes {
		entry := data[6+16*i:]
		wantWidth := byte(size)
		if size >= 256 {
			wantWidth = 0
		}
		if entry[0] != wantWidth || entry[1] != wantWidth {
			t.Fatalf("entry %d (%dx%d): width/height = %d/%d", i, size, size, entry[0], entry[1])
		}
		bytesInRes := binary.LittleEndian.Uint32(entry[8:])
		offset := binary.LittleEndian.Uint32(entry[12:])
		if int(offset)+int(bytesInRes) > len(data) {
			t.Fatalf("entry %d: image out of range (offset=%d size=%d total=%d)", i, offset, bytesInRes, len(data))
		}
		if size >= 256 {
			if !bytes.HasPrefix(data[offset:], []byte{0x89, 'P', 'N', 'G'}) {
				t.Fatalf("entry %d: expected PNG data", i)
			}
		}
	}
}

// TestEncodeDIB checks the 32-bit DIB layout used for the small icon sizes.
func TestEncodeDIB(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	img.SetNRGBA(0, 0, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	data := encodeDIB(img)
	maskRowBytes := ((16 + 31) / 32) * 4
	wantLen := 40 + 16*16*4 + maskRowBytes*16
	if len(data) != wantLen {
		t.Fatalf("DIB length = %d, want %d", len(data), wantLen)
	}
	if got := binary.LittleEndian.Uint32(data[0:]); got != 40 {
		t.Fatalf("biSize = %d", got)
	}
	if got := binary.LittleEndian.Uint32(data[4:]); got != 16 {
		t.Fatalf("biWidth = %d", got)
	}
	if got := binary.LittleEndian.Uint32(data[8:]); got != 32 {
		t.Fatalf("biHeight = %d, want 32 (XOR + AND)", got)
	}
	// Bottom-up: the last row starts first; pixel (0,15) is the first stored pixel.
	first := data[40:]
	if first[0] != 0 || first[1] != 0 || first[2] != 0 || first[3] != 0 {
		t.Fatalf("transparent corner pixel = %v", first[:4])
	}
	// Bottom-up: the last stored row is y=0; its first pixel is (0,0) with
	// BGRA = 30,20,10,255.
	lastRow := data[40+15*16*4:]
	if lastRow[0] != 30 || lastRow[1] != 20 || lastRow[2] != 10 || lastRow[3] != 255 {
		t.Fatalf("opaque pixel BGRA = %v", lastRow[:4])
	}
}

// TestResizeCroppedAlpha checks that opaque colors survive scaling and that
// fully transparent input stays transparent.
func TestResizeCroppedAlpha(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	out := resizeCropped(src, src.Bounds(), 16)
	if got := out.NRGBAAt(8, 8); got != (color.NRGBA{R: 200, G: 100, B: 50, A: 255}) {
		t.Fatalf("opaque pixel = %+v", got)
	}
	empty := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	transparent := resizeCropped(empty, empty.Bounds(), 8)
	if got := transparent.NRGBAAt(4, 4); got.A != 0 {
		t.Fatalf("transparent pixel alpha = %d", got.A)
	}
}
