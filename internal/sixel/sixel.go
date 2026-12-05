// Package sixel encodes images as DEC Sixel data (ESC P ... ESC \).
//
// The encoder is intentionally small and dependency-free: it scales the image
// to a pixel budget derived from terminal cells, quantizes it to a fixed
// palette and writes run-length compressed sixel bands. It targets terminals
// that support sixel graphics; callers are expected to let the user choose
// between sixel and plain text rendering.
package sixel

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
)

// Defaults used when Options fields are zero.
const (
	DefaultCellWidth  = 8
	DefaultCellHeight = 16
	DefaultMaxCols    = 80
	DefaultMaxRows    = 24
)

// Options controls the output geometry and background flattening.
type Options struct {
	// MaxCols / MaxRows is the cell budget the image must fit into.
	MaxCols int
	MaxRows int
	// CellWidth / CellHeight is the assumed pixel size of one terminal cell.
	CellWidth  int
	CellHeight int
	// Background is used to flatten transparent pixels (defaults to white).
	Background color.Color
}

// palette is a 6x6x6 color cube (216 entries).
var palette = func() []color.RGBA {
	levels := []uint8{0, 51, 102, 153, 204, 255}
	out := make([]color.RGBA, 0, 216)
	for _, r := range levels {
		for _, g := range levels {
			for _, b := range levels {
				out = append(out, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}
	return out
}()

// Encode scales img into the configured cell budget and returns sixel data.
// It also reports the number of terminal cells the image covers (both values
// are at least 1 when the image is non-empty).
func Encode(img image.Image, opt Options) (seq string, cols, rows int, err error) {
	if img == nil {
		return "", 0, 0, errors.New("sixel: nil image")
	}
	opt = withDefaults(opt)

	bounds := img.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return "", 0, 0, errors.New("sixel: empty image")
	}
	maxPxW := opt.MaxCols * opt.CellWidth
	maxPxH := opt.MaxRows * opt.CellHeight
	scale := math.Min(float64(maxPxW)/float64(srcW), float64(maxPxH)/float64(srcH))
	if scale <= 0 {
		return "", 0, 0, errors.New("sixel: invalid output budget")
	}
	w := maxInt(1, int(math.Round(float64(srcW)*scale)))
	h := maxInt(1, int(math.Round(float64(srcH)*scale)))
	if w > maxPxW {
		w = maxPxW
	}
	if h > maxPxH {
		h = maxPxH
	}

	pixels := scaleAndQuantize(img, bounds, w, h, opt.Background)
	cols = maxInt(1, (w+opt.CellWidth-1)/opt.CellWidth)
	rows = maxInt(1, (h+opt.CellHeight-1)/opt.CellHeight)
	return encodePixels(pixels, w, h), cols, rows, nil
}

// EncodeNative quantizes and encodes img at its own pixel size (no scaling to a
// cell budget). It is used for interactive, pixel-addressed viewers that build
// an exact-size canvas themselves.
func EncodeNative(img image.Image, background color.Color) (string, error) {
	if img == nil {
		return "", errors.New("sixel: nil image")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return "", errors.New("sixel: empty image")
	}
	if background == nil {
		background = color.Black
	}
	bg := color.RGBAModel.Convert(background).(color.RGBA)
	pixels := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			if a == 0 {
				pixels[y*w+x] = quantizeFast(bg.R, bg.G, bg.B)
				continue
			}
			if a < 0xffff {
				inv := 0xffff - a
				r = (r*0xffff + uint32(bg.R)*0x101*inv) / 0xffff
				g = (g*0xffff + uint32(bg.G)*0x101*inv) / 0xffff
				b = (b*0xffff + uint32(bg.B)*0x101*inv) / 0xffff
			}
			pixels[y*w+x] = quantizeFast(uint8(r>>8), uint8(g>>8), uint8(b>>8))
		}
	}
	return encodePixels(pixels, w, h), nil
}

// quantizeFast maps an RGB triplet to the nearest entry of the 6x6x6 cube,
// without scanning the palette (the cube levels are evenly spaced).
func quantizeFast(r, g, b uint8) uint8 {
	ri := (int(r) + 25) / 51
	gi := (int(g) + 25) / 51
	bi := (int(b) + 25) / 51
	return uint8(ri*36 + gi*6 + bi)
}

func withDefaults(opt Options) Options {
	if opt.MaxCols <= 0 {
		opt.MaxCols = DefaultMaxCols
	}
	if opt.MaxRows <= 0 {
		opt.MaxRows = DefaultMaxRows
	}
	if opt.CellWidth <= 0 {
		opt.CellWidth = DefaultCellWidth
	}
	if opt.CellHeight <= 0 {
		opt.CellHeight = DefaultCellHeight
	}
	if opt.Background == nil {
		opt.Background = color.White
	}
	return opt
}

// scaleAndQuantize resizes the image with nearest-neighbour sampling, flattens
// transparency over the background and maps every pixel to a palette index.
func scaleAndQuantize(img image.Image, bounds image.Rectangle, w, h int, bg color.Color) []uint8 {
	bgRGBA := color.RGBAModel.Convert(bg).(color.RGBA)
	pixels := make([]uint8, w*h)
	cache := make(map[uint32]uint8, 256)
	for y := 0; y < h; y++ {
		sy := bounds.Min.Y + y*bounds.Dy()/h
		for x := 0; x < w; x++ {
			sx := bounds.Min.X + x*bounds.Dx()/w
			r, g, b, a := img.At(sx, sy).RGBA() // 16-bit, premultiplied
			if a == 0 {
				r, g, b = uint32(bgRGBA.R)*0x101, uint32(bgRGBA.G)*0x101, uint32(bgRGBA.B)*0x101
			} else if a < 0xffff {
				// Un-premultiply and blend over the background.
				inv := 0xffff - a
				r = (r*0xffff + uint32(bgRGBA.R)*0x101*inv) / 0xffff
				g = (g*0xffff + uint32(bgRGBA.G)*0x101*inv) / 0xffff
				b = (b*0xffff + uint32(bgRGBA.B)*0x101*inv) / 0xffff
			}
			r8, g8, b8 := uint8(r>>8), uint8(g>>8), uint8(b>>8)
			key := uint32(r8)<<16 | uint32(g8)<<8 | uint32(b8)
			idx, ok := cache[key]
			if !ok {
				idx = quantizeFast(r8, g8, b8)
				cache[key] = idx
			}
			pixels[y*w+x] = idx
		}
	}
	return pixels
}

func nearestPalette(r, g, b uint8) uint8 {
	best := 0
	bestDist := int64(math.MaxInt64)
	for i, p := range palette {
		dr := int32(r) - int32(p.R)
		dg := int32(g) - int32(p.G)
		db := int32(b) - int32(p.B)
		dist := int64(dr*dr + dg*dg + db*db)
		if dist < bestDist {
			bestDist = dist
			best = i
		}
	}
	return uint8(best)
}

// encodePixels writes the sixel stream for an RGB index buffer.
func encodePixels(pixels []uint8, w, h int) string {
	used := make([]bool, len(palette))
	for _, idx := range pixels {
		used[idx] = true
	}

	var b strings.Builder
	b.WriteString("\x1bPq")
	fmt.Fprintf(&b, "\"1;1;%d;%d", w, h)
	for i, present := range used {
		if !present {
			continue
		}
		p := palette[i]
		fmt.Fprintf(&b, "#%d;2;%d;%d;%d", i, int(p.R)*100/255, int(p.G)*100/255, int(p.B)*100/255)
	}

	for y0 := 0; y0 < h; y0 += 6 {
		bandColors := make([]bool, len(palette))
		bandHeight := minInt(6, h-y0)
		for y := y0; y < y0+bandHeight; y++ {
			for x := 0; x < w; x++ {
				bandColors[pixels[y*w+x]] = true
			}
		}
		for i, present := range bandColors {
			if !present {
				continue
			}
			fmt.Fprintf(&b, "#%d", i)
			runChar := byte(0)
			runLen := 0
			flush := func() {
				if runLen == 0 {
					return
				}
				writeRepeat(&b, runChar, runLen)
				runLen = 0
			}
			for x := 0; x < w; x++ {
				bits := 0
				for bit := 0; bit < bandHeight; bit++ {
					if pixels[(y0+bit)*w+x] == uint8(i) {
						bits |= 1 << bit
					}
				}
				ch := byte('?') + byte(bits)
				if runLen > 0 && ch == runChar {
					runLen++
					continue
				}
				flush()
				runChar = ch
				runLen = 1
			}
			flush()
			b.WriteByte('$') // graphics carriage return
		}
		b.WriteByte('-') // graphics newline (next 6-pixel band)
	}
	b.WriteString("\x1b\\")
	return b.String()
}

func writeRepeat(b *strings.Builder, ch byte, n int) {
	for n > 0 {
		if n <= 255 {
			if n >= 4 {
				fmt.Fprintf(b, "!%d%c", n, ch)
				return
			}
			for i := 0; i < n; i++ {
				b.WriteByte(ch)
			}
			return
		}
		// Sixel repeat counts are limited to a single byte (255).
		if n >= 4 {
			fmt.Fprintf(b, "!%d%c", 255, ch)
			n -= 255
			continue
		}
		b.WriteByte(ch)
		n--
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
