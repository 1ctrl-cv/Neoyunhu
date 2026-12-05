package tui

import (
	"bufio"
	"bytes"
	"strings"
	"testing"

	"neoyunhu/internal/config"
)

func TestImageViewerText(t *testing.T) {
	v := &imageViewer{
		img:      testChatImage(),
		protocol: config.ImageProtocolText,
		cols:     60,
		rows:     20,
	}
	var out bytes.Buffer
	v.SetStdout(&out)
	v.SetStdin(strings.NewReader("\n"))
	if err := v.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "按 Enter 返回聊天") {
		t.Fatalf("viewer missing return prompt: %q", got)
	}
	if !strings.Contains(got, "纯文本模式不支持缩放") {
		t.Fatalf("viewer missing text-mode note: %q", got)
	}
}

func TestImageViewerSixelRendersAndQuits(t *testing.T) {
	v := &imageViewer{
		img:      testChatImage(),
		protocol: config.ImageProtocolSixel,
		cols:     40,
		rows:     16,
	}
	var out bytes.Buffer
	v.SetStdout(&out)
	// First frame renders, then "q" quits.
	v.SetStdin(strings.NewReader("q"))
	if err := v.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "\x1bPq") || !strings.Contains(got, "\x1b\\") {
		t.Fatalf("viewer did not emit sixel data")
	}
	if !strings.Contains(got, "缩放") || !strings.Contains(got, "方向键") {
		t.Fatalf("viewer status line missing: %q", got)
	}
}

func TestImageViewerSixelViewerKeys(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader(""))
	quit, zoom, panX, panY := handleViewerKey('+', reader, 1, 0, 0)
	if quit || zoom <= 1 {
		t.Fatalf("zoom in: quit=%v zoom=%v", quit, zoom)
	}
	quit, zoom, panX, panY = handleViewerKey('-', reader, zoom, panX, panY)
	if quit || zoom != 1 {
		t.Fatalf("zoom out: quit=%v zoom=%v", quit, zoom)
	}
	quit, zoom, panX, panY = handleViewerKey('l', reader, zoom, panX, panY)
	if quit || panX >= 0 {
		t.Fatalf("pan right: quit=%v panX=%v", quit, panX)
	}
	quit, zoom, panX, panY = handleViewerKey('k', reader, zoom, panX, panY)
	if quit || panY <= 0 {
		t.Fatalf("pan up: quit=%v panY=%v", quit, panY)
	}
	quit, zoom, panX, panY = handleViewerKey('0', reader, zoom, panX, panY)
	if quit || zoom != 1 || panX != 0 || panY != 0 {
		t.Fatalf("reset: quit=%v zoom=%v pan=%v,%v", quit, zoom, panX, panY)
	}

	// Arrow keys: ESC [ D moves left.
	reader = bufio.NewReader(strings.NewReader("[D"))
	quit, _, panX, _ = handleViewerKey(0x1b, reader, 1, 0, 0)
	if quit || panX <= 0 {
		t.Fatalf("arrow left: quit=%v panX=%v", quit, panX)
	}
	// q quits.
	reader = bufio.NewReader(strings.NewReader(""))
	if quit, _, _, _ := handleViewerKey('q', reader, 1, 0, 0); !quit {
		t.Fatal("q should quit")
	}
}

func TestViewImageCommand(t *testing.T) {
	if cmd := viewImageCommand(testChatImage(), config.ImageProtocolText, 80, 24); cmd == nil {
		t.Fatal("viewImageCommand returned nil")
	}
	if cmd := viewImageCommand(testChatImage(), config.ImageProtocolSixel, 80, 24); cmd == nil {
		t.Fatal("viewImageCommand returned nil")
	}
}

func TestInteractiveSixelSupported(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "vscode")
	t.Setenv("NEOYUNHU_FORCE_SIXEL", "")
	if interactiveSixelSupported() {
		t.Fatal("VS Code terminal should fall back to the text viewer")
	}
	t.Setenv("NEOYUNHU_FORCE_SIXEL", "1")
	if !interactiveSixelSupported() {
		t.Fatal("force override should enable sixel")
	}
	t.Setenv("NEOYUNHU_FORCE_SIXEL", "")
	t.Setenv("TERM_PROGRAM", "Windows_Terminal")
	if !interactiveSixelSupported() {
		t.Fatal("non-VS Code terminals should keep sixel")
	}
}

func TestImageViewerStaticSixelRendersOneFrame(t *testing.T) {
	v := &imageViewer{
		img:         testChatImage(),
		protocol:    config.ImageProtocolSixel,
		staticSixel: true,
		note:        "静态预览",
		cols:        40,
		rows:        16,
	}
	var out bytes.Buffer
	v.SetStdout(&out)
	v.SetStdin(strings.NewReader("q"))
	if err := v.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := out.String()
	if n := strings.Count(got, "\x1bPq"); n != 1 {
		t.Fatalf("static viewer emitted %d sixel frames, want 1", n)
	}
	if !strings.Contains(got, "静态预览") {
		t.Fatalf("static viewer note missing: %q", got)
	}
}
