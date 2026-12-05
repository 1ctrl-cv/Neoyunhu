package tui

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"os"
	"runtime"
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
	v := &imageViewer{
		img:      img,
		protocol: protocol,
		cols:     maxInt(20, width),
		rows:     maxInt(10, height),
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
	cols     int
	rows     int
	in       io.Reader
	out      io.Writer
	errOut   io.Writer
}

func (v *imageViewer) SetStdin(r io.Reader)  { v.in = r }
func (v *imageViewer) SetStdout(w io.Writer) { v.out = w }
func (v *imageViewer) SetStderr(w io.Writer) { v.errOut = w }

func (v *imageViewer) Run() error {
	if v.out == nil {
		return nil
	}
	logging.Info("图片查看器: Run 开始 (protocol=%s)", v.protocol)
	defer func() {
		// Clear the normal screen and let the terminal consume the sixel data
		// before Bubble Tea re-enters the alt screen. Without this some
		// terminals keep processing a large sixel image and appear frozen
		// right after the viewer exits.
		fmt.Fprint(v.out, "\x1b[0m\x1b[2J\x1b[H\x1b[?25h")
		time.Sleep(80 * time.Millisecond)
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
	fmt.Fprintf(v.out, "\x1b[%d;1H\x1b[0m纯文本模式不支持缩放 · 按 Enter 返回聊天", v.rows)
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
	canvasH := maxInt(6, v.rows-2) * cellH
	logging.Info("图片查看器: 画布 %dx%d 像素 (单元格 %dx%d, 字符网格 %dx%d)", canvasW, canvasH, cellW, cellH, v.cols, v.rows)

	fit := math.Min(float64(canvasW)/srcW, float64(canvasH)/srcH)
	zoom := 1.0
	var panX, panY float64
	reader := bufio.NewReader(v.stdin())

	for {
		if err := v.drawSixelCanvas(canvasW, canvasH, fit*zoom, panX, panY); err != nil {
			return err
		}
		v.drawSixelStatus(zoom, bounds.Dx(), bounds.Dy())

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
		return 10, 20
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
func (v *imageViewer) drawSixelCanvas(canvasW, canvasH int, scale, panX, panY float64) error {
	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	bg := color.RGBA{A: 255}
	for y := 0; y < canvasH; y++ {
		for x := 0; x < canvasW; x++ {
			canvas.SetRGBA(x, y, bg)
		}
	}

	bounds := v.img.Bounds()
	srcW := float64(bounds.Dx())
	srcH := float64(bounds.Dy())
	offsetX := (float64(canvasW)-srcW*scale)/2 + panX
	offsetY := (float64(canvasH)-srcH*scale)/2 + panY

	x0 := maxInt(0, int(math.Floor(offsetX)))
	x1 := minInt(canvasW, int(math.Ceil(offsetX+srcW*scale)))
	y0 := maxInt(0, int(math.Floor(offsetY)))
	y1 := minInt(canvasH, int(math.Ceil(offsetY+srcH*scale)))
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			fx := (float64(x) + 0.5 - offsetX) / scale
			fy := (float64(y) + 0.5 - offsetY) / scale
			if fx < 0 || fy < 0 || fx >= srcW || fy >= srcH {
				continue
			}
			var c color.RGBA
			if scale >= 1 {
				c = color.RGBAModel.Convert(v.img.At(
					bounds.Min.X+int(fx), bounds.Min.Y+int(fy))).(color.RGBA)
			} else {
				c = averageRegion(v.img, bounds, fx, fy, 1/scale)
			}
			canvas.SetRGBA(x, y, c)
		}
	}

	seq, err := sixel.EncodeNative(canvas, color.RGBA{A: 255})
	if err != nil {
		return err
	}
	fmt.Fprint(v.out, "\x1b[2J\x1b[H\x1b7")
	fmt.Fprint(v.out, seq)
	fmt.Fprint(v.out, "\x1b8")
	return nil
}

// averageRegion averages a small source region, which gives readable results
// when the image is shown smaller than its native resolution.
func averageRegion(img image.Image, bounds image.Rectangle, fx, fy, size float64) color.RGBA {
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
	var r, g, b, a uint64
	count := 0
	step := size / float64(samples)
	for sy := 0; sy < samples; sy++ {
		for sx := 0; sx < samples; sx++ {
			x := int(fx + (float64(sx)+0.5)*step)
			y := int(fy + (float64(sy)+0.5)*step)
			if x < 0 || y < 0 || x >= bounds.Dx() || y >= bounds.Dy() {
				continue
			}
			cr, cg, cb, ca := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			r += uint64(cr)
			g += uint64(cg)
			b += uint64(cb)
			a += uint64(ca)
			count++
		}
	}
	if count == 0 {
		return color.RGBA{A: 255}
	}
	n := uint64(count)
	return color.RGBA{
		R: uint8((r / n) >> 8),
		G: uint8((g / n) >> 8),
		B: uint8((b / n) >> 8),
		A: uint8((a / n) >> 8),
	}
}

func (v *imageViewer) drawSixelStatus(zoom float64, imgW, imgH int) {
	status := fmt.Sprintf("缩放 %.0f%% · 图像 %dx%d · 方向键/hjkl 移动视口 · +/- 缩放 · 0 重置 · q/Enter 返回",
		zoom*100, imgW, imgH)
	status = truncate(status, maxInt(10, v.cols-1))
	fmt.Fprintf(v.out, "\x1b[%d;1H\x1b[0m\x1b[K%s", v.rows, status)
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
