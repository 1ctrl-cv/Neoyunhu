package tui

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
	"os"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"

	"neoyunhu/internal/captchaimg"
	"neoyunhu/internal/config"
	"neoyunhu/internal/logging"
	"neoyunhu/internal/sixel"
)

// imageViewDoneMsg is delivered after the full-screen image viewer exits.
type imageViewDoneMsg struct{ err error }

// viewImageCommand opens img full-screen. With the sixel protocol the viewer
// renders an interactive pixel canvas (zoom with +/-, pan with arrows/hjkl);
// otherwise it shows an enlarged half-block image.
//
// Bubble Tea releases the terminal while the viewer runs, so the image is
// never drawn inside the scrolling message frame (which cannot repaint sixel
// bitmaps reliably).
func viewImageCommand(img image.Image, protocol string, width, height int) tea.Cmd {
	note := ""
	static := false
	if protocol == config.ImageProtocolSixel && !interactiveSixelSupported() {
		// The VS Code integrated terminal renders a single sixel frame fine but
		// cannot cope with clearing/redrawing the bitmap (its overlay survives
		// text erases and mixes with the TUI). Keep sixel but render one static
		// frame there, like the original viewer.
		static = true
		note = "VS Code 终端：静态 Sixel 预览（不支持缩放/平移，可用 +/- 缩放需在 Windows Terminal 运行）"
	}
	v := &imageViewer{
		img:         img,
		protocol:    protocol,
		note:        note,
		staticSixel: static,
		cols:        maxInt(20, width),
		rows:        maxInt(10, height),
	}
	return tea.Exec(v, func(err error) tea.Msg {
		logging.Info("图片查看器: tea.Exec 回调 (err=%v)", err)
		return imageViewDoneMsg{err: err}
	})
}

// imageViewer implements tea.ExecCommand.
type imageViewer struct {
	img      image.Image
	protocol string
	note     string
	// staticSixel renders one frame and waits (VS Code terminal); repeated
	// frames would mix with its sixel overlay.
	staticSixel bool
	cols        int
	rows        int
	in          io.Reader
	out         io.Writer
	errOut      io.Writer
}

func (v *imageViewer) SetStdin(r io.Reader)  { v.in = r }
func (v *imageViewer) SetStdout(w io.Writer) { v.out = w }
func (v *imageViewer) SetStderr(w io.Writer) { v.errOut = w }

// interactiveSixelSupported reports whether the current terminal can render
// repeatedly redrawn sixel frames without corrupting the TUI. The VS Code
// integrated terminal can show a single frame but its bitmap overlay survives
// text erases, so it gets the static viewer instead.
func interactiveSixelSupported() bool {
	if os.Getenv("NEOYUNHU_FORCE_SIXEL") == "1" {
		return true
	}
	if strings.EqualFold(os.Getenv("TERM_PROGRAM"), "vscode") {
		return false
	}
	return true
}

func (v *imageViewer) Run() error {
	if v.out == nil {
		return nil
	}
	logging.Info("图片查看器: Run 开始 (protocol=%s)", v.protocol)
	defer func() {
		// Terminals such as the VS Code integrated terminal keep a sixel
		// bitmap in an overlay that is not tied to the normal/alt screen
		// buffers: erasing the text cells leaves the old image visible and the
		// next Bubble Tea repaint mixes text with image pixels. A full
		// terminal reset (RIS) clears the graphics overlay as well; wait a
		// moment so the terminal finishes the reset before the TUI returns.
		if v.protocol == config.ImageProtocolSixel {
			// RIS also clears sixel graphics layers that survive ED.
			fmt.Fprint(v.out, "\x1b[0m\x1b[2J\x1b[3J\x1b[H\x1b[?25h\x1bc")
		} else {
			fmt.Fprint(v.out, "\x1b[0m\x1b[2J\x1b[H\x1b[?25h")
		}
		time.Sleep(120 * time.Millisecond)
		logging.Info("图片查看器: Run 结束")
	}()
	// Never address rows/cols beyond the real terminal: writing the status line
	// past the last row would scroll the screen.
	if w, h, err := term.GetSize(os.Stdout.Fd()); err == nil {
		if w > 0 && w < v.cols {
			v.cols = w
		}
		if h > 1 && h < v.rows {
			v.rows = h
		}
	}
	if v.protocol == config.ImageProtocolSixel {
		return v.runSixel()
	}
	return v.runText()
}

// ---------------------------------------------------------------------------
// plain text viewer

func (v *imageViewer) runText() error {
	rendered := captchaimg.Render(v.img, captchaimg.Options{
		MaxCols: v.cols,
		MaxRows: v.rows - 3,
		Color:   colorEnabled(),
	})
	fmt.Fprint(v.out, "\x1b[2J\x1b[H\x1b[0m")
	if rendered != "" {
		for _, line := range splitLines(rendered) {
			fmt.Fprint(v.out, line+"\r\n")
		}
	}
	status := "纯文本模式不支持缩放"
	if v.note != "" {
		status = v.note
	}
	status = truncate(status, maxInt(10, v.cols-1))
	fmt.Fprintf(v.out, "\x1b[%d;1H\x1b[0m\x1b[K%s", maxInt(1, v.rows-1), status)
	fmt.Fprintf(v.out, "\x1b[%d;1H\x1b[0m按 Enter 返回聊天", v.rows)
	reader := bufio.NewReader(v.stdin())
	_, _ = reader.ReadString('\n')
	return nil
}

// ---------------------------------------------------------------------------
// interactive sixel viewer

func (v *imageViewer) runSixel() error {
	bounds := v.img.Bounds()
	srcW := float64(bounds.Dx())
	srcH := float64(bounds.Dy())
	if srcW <= 0 || srcH <= 0 {
		return nil
	}

	stdin := os.Stdin
	if term.IsTerminal(stdin.Fd()) {
		if state, err := term.MakeRaw(stdin.Fd()); err == nil {
			defer func() { _ = term.Restore(stdin.Fd(), state) }()
		}
	}
	cellW, cellH := sixelCellSize()
	canvasW := v.cols * cellW
	canvasH := maxInt(6, v.rows-3) * cellH
	logging.Info("图片查看器: 画布 %dx%d 像素 (单元格 %dx%d, 字符网格 %dx%d)", canvasW, canvasH, cellW, cellH, v.cols, v.rows)

	fit := math.Min(float64(canvasW)/srcW, float64(canvasH)/srcH)
	zoom := 1.0
	var panX, panY float64
	reader := bufio.NewReader(v.stdin())
	srcRGBA := toRGBAImage(v.img)
	// Build the adaptive palette once: rebuilding it on every zoom/pan frame
	// was the main reason the viewer became slow.
	pal := sixel.NewPalette(srcRGBA, color.Black)
	// The hint/status line goes on the first row and the image starts below it,
	// so a tall sixel can never paint over the hint.
	fmt.Fprint(v.out, "\x1b[2J\x1b[H")

	if v.staticSixel {
		// Single frame (VS Code terminal): after this the bitmap must not be
		// redrawn or cleared, otherwise its overlay mixes with the text layer.
		status := v.note
		if status == "" {
			status = "静态 Sixel 预览 (Enter/q 返回)"
		}
		status = truncate(status, maxInt(10, v.cols-1))
		fmt.Fprintf(v.out, "\x1b[1;1H\x1b[0m\x1b[K%s\x1b[2;1H", status)
		if err := v.drawSixelCanvas(srcRGBA, pal, canvasW, canvasH, fit, 0, 0); err != nil {
			return err
		}
		for {
			b, err := reader.ReadByte()
			if err != nil {
				return nil
			}
			if b == 'q' || b == 'Q' || b == '\r' || b == '\n' || b == 0x1b {
				return nil
			}
		}
	}

	for {
		v.drawSixelStatus(zoom, bounds.Dx(), bounds.Dy())
		if err := v.drawSixelCanvas(srcRGBA, pal, canvasW, canvasH, fit*zoom, panX, panY); err != nil {
			return err
		}

		// Process the keys that are already buffered before drawing again: a
		// burst of key repeats should not enqueue one (slow) sixel repaint per
		// byte. Input is read synchronously, so no background reader survives
		// the viewer and steals keys from Bubble Tea afterwards.
		for {
			b, err := reader.ReadByte()
			if err != nil {
				return nil
			}
			quit, nzoom, npanX, npanY := handleViewerKey(b, reader, zoom, panX, panY)
			zoom, panX, panY = nzoom, npanX, npanY
			if quit {
				return nil
			}
			if reader.Buffered() == 0 {
				break
			}
		}
	}
}

// handleViewerKey applies one key. It returns quit=true when the viewer should
// close.
func handleViewerKey(b byte, reader *bufio.Reader, zoom, panX, panY float64) (quit bool, nextZoom, nextPanX, nextPanY float64) {
	nextZoom, nextPanX, nextPanY = zoom, panX, panY
	switch b {
	case 'q', 'Q', '\r', '\n':
		return true, zoom, panX, panY
	case '+', '=':
		nextZoom = math.Min(8, zoom*1.25)
	case '-', '_':
		nextZoom = math.Max(0.2, zoom/1.25)
	case '0':
		nextZoom, nextPanX, nextPanY = 1, 0, 0
	case 'h', 'a':
		nextPanX += 32
	case 'l', 'd':
		nextPanX -= 32
	case 'k', 'w':
		nextPanY += 32
	case 'j', 's':
		nextPanY -= 32
	case 0x1b:
		// Arrow keys arrive as ESC [ A/B/C/D. Read the sequence synchronously;
		// a lone ESC waits for the next key instead of leaving a background
		// reader that would steal input after exit.
		next, ok := readByteBlocking(reader)
		if !ok || next != '[' {
			return false, nextZoom, nextPanX, nextPanY
		}
		dir, ok := readByteBlocking(reader)
		if !ok {
			return false, nextZoom, nextPanX, nextPanY
		}
		switch dir {
		case 'A':
			nextPanY += 32
		case 'B':
			nextPanY -= 32
		case 'C':
			nextPanX -= 32
		case 'D':
			nextPanX += 32
		}
	}
	return false, nextZoom, nextPanX, nextPanY
}

// sixelCellSize returns the pixel size Windows Terminal and other sixel
// terminals use for one sixel "virtual cell". Windows Terminal always reports
// 10x20 through CSI 16 t but does not reliably expose the response to this
// program; using the known size directly avoids a startup probe that would need
// a background stdin reader (which then steals input from Bubble Tea).
func sixelCellSize() (width, height int) {
	if runtime.GOOS == "windows" {
		// Width 10 matches the Windows Terminal sixel virtual cell; keep the
		// height conservative (16 instead of 20) so the canvas cannot grow
		// taller than the real text area and cover the status line.
		return 10, 16
	}
	return 8, 16
}

func readByteBlocking(reader *bufio.Reader) (byte, bool) {
	b, err := reader.ReadByte()
	if err != nil {
		return 0, false
	}
	return b, true
}

// drawSixelCanvas paints the visible window of the image into a black canvas
// and writes it as one sixel image, replacing the previous frame entirely.
// toRGBAImage converts an image to *image.RGBA once, so per-frame panning can
// sample it through Pix instead of the slow image.Image interface.
func toRGBAImage(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

func (v *imageViewer) drawSixelCanvas(src *image.RGBA, pal *sixel.Palette, canvasW, canvasH int, scale, panX, panY float64) error {
	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	// Opaque black background: fill one row and copy it down.
	bgRow := make([]byte, canvasW*4)
	for i := 0; i < len(bgRow); i += 4 {
		bgRow[i+3] = 255
	}
	for y := 0; y < canvasH; y++ {
		off := y * canvas.Stride
		copy(canvas.Pix[off:off+canvasW*4], bgRow)
	}

	bounds := src.Bounds()
	srcW := float64(bounds.Dx())
	srcH := float64(bounds.Dy())
	offsetX := (float64(canvasW)-srcW*scale)/2 + panX
	offsetY := (float64(canvasH)-srcH*scale)/2 + panY

	x0 := maxInt(0, int(math.Floor(offsetX)))
	x1 := minInt(canvasW, int(math.Ceil(offsetX+srcW*scale)))
	y0 := maxInt(0, int(math.Floor(offsetY)))
	y1 := minInt(canvasH, int(math.Ceil(offsetY+srcH*scale)))
	for y := y0; y < y1; y++ {
		fy := (float64(y) + 0.5 - offsetY) / scale
		if fy < 0 || fy >= srcH {
			continue
		}
		dstOff := y * canvas.Stride
		for x := x0; x < x1; x++ {
			fx := (float64(x) + 0.5 - offsetX) / scale
			if fx < 0 || fx >= srcW {
				continue
			}
			var c color.RGBA
			if scale >= 1 {
				sx := bounds.Min.X + int(fx)
				sy := bounds.Min.Y + int(fy)
				soff := sy*src.Stride + sx*4
				c = color.RGBA{
					R: src.Pix[soff],
					G: src.Pix[soff+1],
					B: src.Pix[soff+2],
					A: src.Pix[soff+3],
				}
			} else {
				c = averageRegionRGBA(src, fx, fy, 1/scale)
			}
			doff := dstOff + x*4
			canvas.Pix[doff] = c.R
			canvas.Pix[doff+1] = c.G
			canvas.Pix[doff+2] = c.B
			canvas.Pix[doff+3] = 255
		}
	}

	seq, err := pal.EncodeRGBA(canvas)
	if err != nil {
		return err
	}
	fmt.Fprint(v.out, "\x1b7")
	fmt.Fprint(v.out, seq)
	fmt.Fprint(v.out, "\x1b8")
	return nil
}

// averageRegion averages a small source region, which gives readable results
// when the image is shown smaller than its native resolution.
func averageRegionRGBA(src *image.RGBA, fx, fy, size float64) color.RGBA {
	if size < 1 {
		size = 1
	}
	if size > 4 {
		size = 4
	}
	samples := int(math.Ceil(size))
	if samples < 1 {
		samples = 1
	}
	if samples > 4 {
		samples = 4
	}
	bounds := src.Bounds()
	var r, g, b, a uint64
	count := uint64(0)
	step := size / float64(samples)
	for sy := 0; sy < samples; sy++ {
		for sx := 0; sx < samples; sx++ {
			x := int(fx + (float64(sx)+0.5)*step)
			y := int(fy + (float64(sy)+0.5)*step)
			if x < 0 || y < 0 || x >= bounds.Dx() || y >= bounds.Dy() {
				continue
			}
			off := (bounds.Min.Y+y)*src.Stride + (bounds.Min.X+x)*4
			r += uint64(src.Pix[off])
			g += uint64(src.Pix[off+1])
			b += uint64(src.Pix[off+2])
			a += uint64(src.Pix[off+3])
			count++
		}
	}
	if count == 0 {
		return color.RGBA{A: 255}
	}
	return color.RGBA{
		R: uint8(r / count),
		G: uint8(g / count),
		B: uint8(b / count),
		A: uint8(a / count),
	}
}
func (v *imageViewer) drawSixelStatus(zoom float64, imgW, imgH int) {
	status := fmt.Sprintf("缩放 %.0f%% · 图像 %dx%d · 方向键/hjkl 移动视口 · +/- 缩放 · 0 重置 · q/Enter 返回",
		zoom*100, imgW, imgH)
	status = truncate(status, maxInt(10, v.cols-1))
	fmt.Fprintf(v.out, "\x1b[1;1H\x1b[0m\x1b[K%s\x1b[2;1H", status)
}

func (v *imageViewer) stdin() io.Reader {
	if v.in != nil {
		return v.in
	}
	return os.Stdin
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
