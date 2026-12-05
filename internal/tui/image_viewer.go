package tui

import (
	"bufio"
	"fmt"
	"image"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"neoyunhu/internal/captchaimg"
	"neoyunhu/internal/config"
	"neoyunhu/internal/sixel"
)

// imageViewDoneMsg is delivered after the full-screen image viewer exits.
type imageViewDoneMsg struct{ err error }

// viewImageCommand opens img full-screen. With the sixel protocol it is drawn
// with DEC sixel graphics; otherwise with ANSI half blocks. Bubble Tea releases
// the terminal while the viewer runs, so the image is never drawn inside the
// scrolling message frame (which cannot repaint sixel bitmaps reliably).
func viewImageCommand(img image.Image, protocol string, width, height int) tea.Cmd {
	width = maxInt(20, width)
	height = maxInt(10, height)
	v := &imageViewer{width: width, height: height}
	if protocol == config.ImageProtocolSixel {
		seq, _, _, err := sixel.Encode(img, sixel.Options{
			MaxCols: width,
			MaxRows: height - 3,
		})
		if err == nil {
			v.sixel = seq
		}
	}
	if v.sixel == "" {
		rendered := captchaimg.Render(img, captchaimg.Options{
			MaxCols: width,
			MaxRows: height - 4,
			Color:   colorEnabled(),
		})
		if rendered != "" {
			v.lines = strings.Split(rendered, "\n")
		}
	}
	return tea.Exec(v, func(err error) tea.Msg {
		return imageViewDoneMsg{err: err}
	})
}

// imageViewer implements tea.ExecCommand: it paints the image on the normal
// screen, waits for Enter and lets Bubble Tea restore its alt screen afterwards.
type imageViewer struct {
	sixel         string
	lines         []string
	width, height int

	in     io.Reader
	out    io.Writer
	errOut io.Writer
}

func (v *imageViewer) SetStdin(r io.Reader)  { v.in = r }
func (v *imageViewer) SetStdout(w io.Writer) { v.out = w }
func (v *imageViewer) SetStderr(w io.Writer) { v.errOut = w }

func (v *imageViewer) Run() error {
	if v.out == nil {
		return nil
	}
	fmt.Fprint(v.out, "\x1b[2J\x1b[H\x1b[0m")
	if v.sixel != "" {
		// Save/restore the cursor so the prompt below is not overwritten by the
		// image's own cursor movement (terminals differ here).
		fmt.Fprint(v.out, "\x1b7"+v.sixel+"\x1b8")
	} else {
		for _, line := range v.lines {
			fmt.Fprint(v.out, line+"\r\n")
		}
	}
	fmt.Fprintf(v.out, "\x1b[%d;1H\x1b[0m按 Enter 返回聊天", v.height)
	if v.in != nil {
		reader := bufio.NewReader(v.in)
		_, _ = reader.ReadString('\n')
	}
	return nil
}
