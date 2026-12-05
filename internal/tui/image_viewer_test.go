package tui

import (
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

func TestImageViewerSixelZoomAndPan(t *testing.T) {
	v := &imageViewer{
		img:      testChatImage(),
		protocol: config.ImageProtocolSixel,
		cols:     40,
		rows:     16,
	}
	var out bytes.Buffer
	v.SetStdout(&out)
	// zoom in, pan right, then quit: multiple frames must be rendered.
	v.SetStdin(strings.NewReader("+lq"))
	if err := v.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if n := strings.Count(out.String(), "\x1bPq"); n < 3 {
		t.Fatalf("rendered %d frames, want >= 3", n)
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
