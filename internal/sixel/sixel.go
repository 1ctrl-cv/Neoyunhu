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
	"sort"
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

// Palette is a precomputed adaptive palette (up to 256 sixel colour
// registers) with a bin -> palette-index lookup. Build it once per image and
// reuse it for every viewer frame: rebuilding the palette per frame is what
// made zooming/panning slow.
type Palette struct {
	colors     []color.RGBA
	binToIndex [paletteColorBins]uint8
}

// NewPalette builds an adaptive palette from the image's actual colours. The
// background colour is always added so the viewer's black canvas maps exactly.
func NewPalette(img image.Image, background color.Color) *Palette {
	rgbs := flattenImage(img, background)
	colors := paletteColorsFromPixels(rgbs)
	if len(colors) < 256 && background != nil {
		bg := color.RGBAModel.Convert(background).(color.RGBA)
		bg.A = 255
		found := false
		for _, c := range colors {
			if c.R == bg.R && c.G == bg.G && c.B == bg.B {
				found = true
				break
			}
		}
		if !found {
			colors = append(colors, bg)
		}
	}
	p := &Palette{colors: colors}
	p.binToIndex = buildBinLookup(colors)
	return p
}

// Encode encodes img using the precomputed palette.
func (p *Palette) Encode(img image.Image, background color.Color) (string, error) {
	if img == nil {
		return "", errors.New("sixel: nil image")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return "", errors.New("sixel: empty image")
	}
	indices := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			r8, g8, b8 := flattenRGBA(r, g, b, a, background)
			indices[y*w+x] = p.binToIndex[binIndex(r8, g8, b8)]
		}
	}
	return encodeWithPalette(indices, w, h, p.colors), nil
}

// EncodeRGBA is the fast path for the viewer canvas: it reads Pix directly.
func (p *Palette) EncodeRGBA(img *image.RGBA) (string, error) {
	if img == nil {
		return "", errors.New("sixel: nil image")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return "", errors.New("sixel: empty image")
	}
	indices := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		off := (bounds.Min.Y+y)*img.Stride + bounds.Min.X*4
		for x := 0; x < w; x++ {
			indices[y*w+x] = p.binToIndex[binIndex(img.Pix[off], img.Pix[off+1], img.Pix[off+2])]
			off += 4
		}
	}
	return encodeWithPalette(indices, w, h, p.colors), nil
}

// EncodeNative builds a palette from img and encodes it at its own pixel size.
func EncodeNative(img image.Image, background color.Color) (string, error) {
	p := NewPalette(img, background)
	return p.Encode(img, background)
}

func flattenImage(img image.Image, background color.Color) []color.RGBA {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	out := make([]color.RGBA, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			r8, g8, b8 := flattenRGBA(r, g, b, a, background)
			out[y*w+x] = color.RGBA{R: r8, G: g8, B: b8, A: 255}
		}
	}
	return out
}

func flattenRGBA(r, g, b, a uint32, background color.Color) (uint8, uint8, uint8) {
	if background == nil {
		background = color.Black
	}
	bg := color.RGBAModel.Convert(background).(color.RGBA)
	if a == 0 {
		return bg.R, bg.G, bg.B
	}
	if a < 0xffff {
		inv := 0xffff - a
		r = (r*0xffff + uint32(bg.R)*0x101*inv) / 0xffff
		g = (g*0xffff + uint32(bg.G)*0x101*inv) / 0xffff
		b = (b*0xffff + uint32(bg.B)*0x101*inv) / 0xffff
	}
	return uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)
}

// buildBinLookup precomputes the nearest palette entry for every 5-bit bin.
func buildBinLookup(colors []color.RGBA) [paletteColorBins]uint8 {
	var lookup [paletteColorBins]uint8
	for i := 0; i < paletteColorBins; i++ {
		rep := color.RGBA{
			R: uint8(((i>>10)&31)<<3 | 4),
			G: uint8(((i>>5)&31)<<3 | 4),
			B: uint8((i&31)<<3 | 4),
			A: 255,
		}
		best := 0
		bestDist := int64(math.MaxInt64)
		for j, c := range colors {
			if dist := colorDistance(rep, c); dist < bestDist {
				bestDist = dist
				best = j
			}
		}
		lookup[i] = uint8(best)
	}
	return lookup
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

// paletteColorBins is the size of the 5-bit-per-channel histogram used by the
// adaptive palette builder (32x32x32 bins).
const paletteColorBins = 1 << 15

type colorBin struct {
	count   uint64
	r, g, b uint64
}

func binIndex(r, g, b uint8) int {
	return int(r>>3)<<10 | int(g>>3)<<5 | int(b>>3)
}

func avgBin(b colorBin) color.RGBA {
	if b.count == 0 {
		return color.RGBA{}
	}
	n := b.count
	return color.RGBA{
		R: uint8((b.r + n/2) / n),
		G: uint8((b.g + n/2) / n),
		B: uint8((b.b + n/2) / n),
		A: 255,
	}
}

func colorDistance(a, b color.RGBA) int64 {
	dr := int64(a.R) - int64(b.R)
	dg := int64(a.G) - int64(b.G)
	db := int64(a.B) - int64(b.B)
	return dr*dr + dg*dg + db*db
}

// adaptivePalette builds a palette from the image's actual colors (up to 256
// registers): exact colors when the image has few enough distinct colors,
// otherwise a median-cut palette. This avoids the visible color shift of a
// fixed 6x6x6 cube.
func adaptivePalette(rgbs []color.RGBA) ([]color.RGBA, []uint8) {
	var bins [paletteColorBins]colorBin
	for _, c := range rgbs {
		i := binIndex(c.R, c.G, c.B)
		bins[i].count++
		bins[i].r += uint64(c.R)
		bins[i].g += uint64(c.G)
		bins[i].b += uint64(c.B)
	}
	used := make([]int, 0, 1024)
	for i := range bins {
		if bins[i].count > 0 {
			used = append(used, i)
		}
	}
	if len(used) == 0 {
		return []color.RGBA{{A: 255}}, []uint8{}
	}

	var pal []color.RGBA
	if len(used) <= 256 {
		pal = make([]color.RGBA, 0, len(used))
		for _, i := range used {
			pal = append(pal, avgBin(bins[i]))
		}
	} else {
		pal = medianCutPalette(&bins, used, 256)
	}

	// Map every used bin to its nearest palette entry once.
	binToPal := make(map[int]uint8, len(used))
	for _, i := range used {
		rep := avgBin(bins[i])
		best := 0
		bestDist := int64(math.MaxInt64)
		for j, p := range pal {
			if dist := colorDistance(rep, p); dist < bestDist {
				bestDist = dist
				best = j
			}
		}
		binToPal[i] = uint8(best)
	}

	indices := make([]uint8, len(rgbs))
	for j, c := range rgbs {
		indices[j] = binToPal[binIndex(c.R, c.G, c.B)]
	}
	return pal, indices
}

// paletteColorsFromPixels builds up to 256 palette colours from actual pixels.
func paletteColorsFromPixels(rgbs []color.RGBA) []color.RGBA {
	var bins [paletteColorBins]colorBin
	for _, c := range rgbs {
		i := binIndex(c.R, c.G, c.B)
		bins[i].count++
		bins[i].r += uint64(c.R)
		bins[i].g += uint64(c.G)
		bins[i].b += uint64(c.B)
	}
	used := make([]int, 0, 1024)
	for i := range bins {
		if bins[i].count > 0 {
			used = append(used, i)
		}
	}
	if len(used) == 0 {
		return []color.RGBA{{A: 255}}
	}
	if len(used) <= 256 {
		pal := make([]color.RGBA, 0, len(used))
		for _, i := range used {
			pal = append(pal, avgBin(bins[i]))
		}
		return pal
	}
	return medianCutPalette(&bins, used, 256)
}
func medianCutPalette(bins *[paletteColorBins]colorBin, used []int, maxColors int) []color.RGBA {
	boxes := [][]int{used}
	for len(boxes) < maxColors {
		bestIdx := -1
		bestChannel := 0
		bestSpread := 0
		for bi, box := range boxes {
			if len(box) < 2 {
				continue
			}
			channel, spread := longestChannel(bins, box)
			if spread > bestSpread {
				bestSpread = spread
				bestIdx = bi
				bestChannel = channel
			}
		}
		if bestIdx < 0 {
			break
		}
		box := boxes[bestIdx]
		sort.SliceStable(box, func(i, j int) bool {
			return channelValue(bins, box[i], bestChannel) <
				channelValue(bins, box[j], bestChannel)
		})
		var total uint64
		for _, i := range box {
			total += bins[i].count
		}
		var cumulative uint64
		split := len(box) / 2
		for k, i := range box {
			cumulative += bins[i].count
			if cumulative >= total/2 {
				split = k + 1
				break
			}
		}
		if split < 1 {
			split = 1
		}
		if split > len(box)-1 {
			split = len(box) - 1
		}
		left := append([]int(nil), box[:split]...)
		right := append([]int(nil), box[split:]...)
		boxes[bestIdx] = left
		boxes = append(boxes, right)
	}

	pal := make([]color.RGBA, 0, len(boxes))
	for _, box := range boxes {
		var count, r, g, b uint64
		for _, i := range box {
			count += bins[i].count
			r += bins[i].r
			g += bins[i].g
			b += bins[i].b
		}
		if count == 0 {
			continue
		}
		pal = append(pal, color.RGBA{
			R: uint8((r + count/2) / count),
			G: uint8((g + count/2) / count),
			B: uint8((b + count/2) / count),
			A: 255,
		})
	}
	return pal
}

func longestChannel(bins *[paletteColorBins]colorBin, box []int) (int, int) {
	minR, minG, minB := 255, 255, 255
	maxR, maxG, maxB := 0, 0, 0
	for _, i := range box {
		c := avgBin(bins[i])
		if int(c.R) < minR {
			minR = int(c.R)
		}
		if int(c.R) > maxR {
			maxR = int(c.R)
		}
		if int(c.G) < minG {
			minG = int(c.G)
		}
		if int(c.G) > maxG {
			maxG = int(c.G)
		}
		if int(c.B) < minB {
			minB = int(c.B)
		}
		if int(c.B) > maxB {
			maxB = int(c.B)
		}
	}
	channel := 0
	spread := maxR - minR
	if gs := maxG - minG; gs > spread {
		channel = 1
		spread = gs
	}
	if bs := maxB - minB; bs > spread {
		channel = 2
		spread = bs
	}
	return channel, spread
}

func channelValue(bins *[paletteColorBins]colorBin, idx, channel int) int {
	c := avgBin(bins[idx])
	switch channel {
	case 1:
		return int(c.G)
	case 2:
		return int(c.B)
	default:
		return int(c.R)
	}
}

func percent(v uint8) int {
	return (int(v)*100 + 127) / 255
}

// encodePixels writes the sixel stream for the fixed 6x6x6 cube.
func encodePixels(pixels []uint8, w, h int) string {
	return encodeWithPalette(pixels, w, h, palette)
}

// encodeWithPalette writes the sixel stream for an arbitrary palette.
func encodeWithPalette(pixels []uint8, w, h int, pal []color.RGBA) string {
	used := make([]bool, len(pal))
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
		p := pal[i]
		fmt.Fprintf(&b, "#%d;2;%d;%d;%d", i,
			percent(p.R), percent(p.G), percent(p.B))
	}

	// Encode each 6-pixel band by building one bit mask per color in a single
	// pass over the pixels (instead of rescanning the whole band once per
	// color, which made large palettes quadratic).
	masks := make([][]byte, len(pal))
	minX := make([]int, len(pal))
	maxX := make([]int, len(pal))
	bandUsed := make([]bool, len(pal))
	for y0 := 0; y0 < h; y0 += 6 {
		for i := range bandUsed {
			bandUsed[i] = false
		}
		bandHeight := minInt(6, h-y0)
		for x := 0; x < w; x++ {
			for bit := 0; bit < bandHeight; bit++ {
				c := pixels[(y0+bit)*w+x]
				if !bandUsed[c] {
					bandUsed[c] = true
					if masks[c] == nil {
						masks[c] = make([]byte, w)
					} else {
						clear(masks[c])
					}
					minX[c] = x
					maxX[c] = x
				}
				masks[c][x] |= 1 << bit
				if x < minX[c] {
					minX[c] = x
				}
				if x > maxX[c] {
					maxX[c] = x
				}
			}
		}
		for i := 0; i < len(pal); i++ {
			if !bandUsed[i] {
				continue
			}
			encodeColorLine(&b, i, masks[i], minX[i], maxX[i])
		}
		b.WriteByte('-') // graphics newline (next 6-pixel band)
	}
	b.WriteString("\x1b\\")
	return b.String()
}

// encodeColorLine writes one sixel colour line for a 6-pixel band. The leading
// '?' characters are required: sixel chars address columns starting at 0, so
// skipping the empty columns before minX would shift every pixel of this
// colour left (this was the cause of the garbled viewer image).
func encodeColorLine(b *strings.Builder, colorIndex int, mask []byte, minX, maxX int) {
	fmt.Fprintf(b, "#%d", colorIndex)
	if minX > 0 {
		writeRepeat(b, '?', minX)
	}
	runChar := byte(0)
	runLen := 0
	flush := func() {
		if runLen == 0 {
			return
		}
		writeRepeat(b, runChar, runLen)
		runLen = 0
	}
	for x := minX; x <= maxX; x++ {
		ch := byte('?') + mask[x]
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
