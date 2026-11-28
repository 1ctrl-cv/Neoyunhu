package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// TestTerminalHeightInset verifies the Windows Console Host safety row keeps
// the rendered frame one row short and that all lines still fit the width.
func TestTerminalHeightInset(t *testing.T) {
	SetTerminalHeightInset(1)
	t.Cleanup(func() { SetTerminalHeightInset(0) })

	if w, h := screenSize(100, 32); w != 100 || h != 31 {
		t.Fatalf("screenSize = %dx%d, want 100x31", w, h)
	}

	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	lines := strings.Split(app.View(), "\n")
	if len(lines) != 31 {
		t.Fatalf("view height = %d, want 31", len(lines))
	}
	for i, line := range lines {
		if width := lipgloss.Width(line); width > 100 {
			t.Errorf("line %d width %d > 100", i, width)
		}
	}
}
