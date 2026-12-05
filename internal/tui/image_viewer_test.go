package tui

import (
	"bytes"
	"strings"
	"testing"

	"neoyunhu/internal/config"
)

func TestImageViewerText(t *testing.T) {
	v := &imageViewer{
		lines:  []string{"hello", "world"},
		width:  40,
		height: 10,
	}
	var out bytes.Buffer
	v.SetStdout(&out)
	v.SetStdin(strings.NewReader("\n"))
	if err := v.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "hello") || !strings.Contains(got, "world") {
		t.Fatalf("viewer did not print lines: %q", got)
	}
	if !strings.Contains(got, "按 Enter 返回聊天") {
		t.Fatalf("viewer missing return prompt: %q", got)
	}
}

func TestImageViewerSixel(t *testing.T) {
	v := &imageViewer{
		sixel:  "\x1bPq#0;2;0;0;0~\x1b\\",
		width:  40,
		height: 10,
	}
	var out bytes.Buffer
	v.SetStdout(&out)
	v.SetStdin(strings.NewReader("\n"))
	if err := v.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "\x1bPq") || !strings.Contains(got, "\x1b\\") {
		t.Fatalf("viewer did not emit sixel data: %q", got)
	}
}

func TestViewImageCommandFallsBackToText(t *testing.T) {
	cmd := viewImageCommand(testChatImage(), config.ImageProtocolText, 80, 24)
	if cmd == nil {
		t.Fatal("viewImageCommand returned nil")
	}
}
