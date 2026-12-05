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

func TestParseCellSizeResponse(t *testing.T) {
	w, h, ok := parseCellSizeResponse([]byte("\x1b[6;20;10t"))
	if !ok || w != 10 || h != 20 {
		t.Fatalf("parse = %d,%d,%v want 10,20,true", w, h, ok)
	}
	// Junk around the response is fine; incomplete responses are rejected.
	if _, _, ok := parseCellSizeResponse([]byte("\x1b[6;20;")); ok {
		t.Fatal("incomplete response should not parse")
	}
	buf := []byte("\x1b[?25h\x1b[6;33;17t")
	if w, h, ok := parseCellSizeResponse(buf); !ok || w != 17 || h != 33 {
		t.Fatalf("parse with prefix = %d,%d,%v", w, h, ok)
	}
}

func TestProbeCellSizeWithoutResponse(t *testing.T) {
	stream := newKeyStream(strings.NewReader(""))
	var out bytes.Buffer
	if _, _, ok := probeCellSize(&out, stream); ok {
		t.Fatal("probe should fail without a terminal response")
	}
	if !strings.Contains(out.String(), "\x1b[16t") {
		t.Fatalf("probe did not send the query: %q", out.String())
	}
}
