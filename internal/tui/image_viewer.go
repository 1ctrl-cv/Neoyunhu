package tui

import (
	"bufio"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"os"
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
	stream := newKeyStream(v.stdin())
	cellW, cellH := 8, 16
	if term.IsTerminal(stdin.Fd()) {
		if state, err := term.MakeRaw(stdin.Fd()); err == nil {
			defer func() { _ = term.Restore(stdin.Fd(), state) }()
			if w, h, ok := probeCellSize(v.out, stream); ok {
				cellW, cellH = w, h
			}
		}
	}
	if cellW <= 0 || cellH <= 0 {
		cellW, cellH = 8, 16
	}
	// Windows Terminal reports its sixel "virtual cell" (10x20) through CSI 16 t,
	// so the canvas covers the whole text area instead of leaving black margins.
	// Other terminals report their real cell size.
	canvasW := v.cols * cellW
	canvasH := maxInt(6, v.rows-2) * cellH
	logging.Info("图片查看器: 画布 %dx%d 像素 (单元格 %dx%d, 字符网格 %dx%d)", canvasW, canvasH, cellW, cellH, v.cols, v.rows)

	fit := math.Min(float64(canvasW)/srcW, float64(canvasH)/srcH)
	zoom := 1.0
	var panX, panY float64

	for {
		if err := v.drawSixelCanvas(canvasW, canvasH, fit*zoom, panX, panY); err != nil {
			return err
		}
		v.drawSixelStatus(zoom, bounds.Dx(), bounds.Dy())

		b, ok := stream.next(0)
		if !ok {
			return nil
		}
		switch b {
		case 'q', 'Q', '\r', '\n':
			return nil
		case '+', '=':
			zoom = math.Min(8, zoom*1.25)
		case '-', '_':
			zoom = math.Max(0.2, zoom/1.25)
		case '0':
			zoom, panX, panY = 1, 0, 0
		case 'h', 'a':
			panX -= 32
		case 'l', 'd':
			panX += 32
		case 'k', 'w':
			panY -= 32
		case 'j', 's':
			panY += 32
		case 0x1b:
			// Arrow keys arrive as ESC [ A/B/C/D. Other escape sequences (for
			// example a late cell-size response) are ignored; a lone ESC exits.
			next, ok := stream.next(120 * time.Millisecond)
			if !ok {
				return nil
			}
			if next != '[' {
				continue
			}
			dir, ok := stream.next(120 * time.Millisecond)
			if !ok {
				continue
			}
			switch dir {
			case 'A':
				panY -= 32
			case 'B':
				panY += 32
			case 'C':
				panX += 32
			case 'D':
				panX -= 32
			}
		}
	}
}

// keyStream reads terminal bytes on a goroutine so the viewer can wait for
// optional escape-sequence responses with a timeout while still supporting
// blocking key input.
type keyStream struct {
	ch chan byte
}

func newKeyStream(r io.Reader) *keyStream {
	k := &keyStream{ch: make(chan byte, 256)}
	go func() {
		reader := bufio.NewReader(r)
		for {
			b, err := reader.ReadByte()
			if err != nil {
				close(k.ch)
				return
			}
			k.ch <- b
		}
	}()
	return k
}

// next returns the next byte; with timeout <= 0 it blocks until input or EOF.
func (k *keyStream) next(timeout time.Duration) (byte, bool) {
	if timeout <= 0 {
		b, ok := <-k.ch
		return b, ok
	}
	select {
	case b, ok := <-k.ch:
		return b, ok
	case <-time.After(timeout):
		return 0, false
	}
}

// probeCellSize asks the terminal for its character cell size (CSI 16 t,
// response CSI 6 ; height ; width t). Windows Terminal answers with its sixel
// virtual cell size (10x20); most other sixel terminals answer with the real
// cell size. ok is false when the terminal does not answer.
func probeCellSize(out io.Writer, stream *keyStream) (width, height int, ok bool) {
	fmt.Fprint(out, "\x1b[16t")
	buf := make([]byte, 0, 32)
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		b, got := stream.next(time.Until(deadline))
		if !got {
			break
		}
		buf = append(buf, b)
		if w, h, parsed := parseCellSizeResponse(buf); parsed {
			return w, h, true
		}
		if len(buf) > 64 {
			break
		}
	}
	return 0, 0, false
}

// parseCellSizeResponse parses CSI 6 ; height ; width t from accumulated bytes.
func parseCellSizeResponse(buf []byte) (width, height int, ok bool) {
	for i := 0; i+3 < len(buf); i++ {
		if buf[i] != 0x1b || buf[i+1] != '[' || buf[i+2] != '6' || buf[i+3] != ';' {
			continue
		}
		j := i + 4
		h, n1 := parseDec(buf[j:])
		if n1 == 0 || j+n1 >= len(buf) || buf[j+n1] != ';' {
			continue
		}
		w, n2 := parseDec(buf[j+n1+1:])
		if n2 == 0 || j+n1+1+n2 >= len(buf) || buf[j+n1+1+n2] != 't' {
			continue
		}
		if w > 0 && h > 0 {
			return w, h, true
		}
	}
	return 0, 0, false
}

func parseDec(b []byte) (int, int) {
	n := 0
	i := 0
	for ; i < len(b) && b[i] >= '0' && b[i] <= '9'; i++ {
		n = n*10 + int(b[i]-'0')
	}
	return n, i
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
	status := fmt.Sprintf("缩放 %.0f%% · 图像 %dx%d · 方向键/hjkl 移动 · +/- 缩放 · 0 重置 · q/Enter 返回",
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
