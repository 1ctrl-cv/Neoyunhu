package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// TestTinyTerminalShowsHint verifies that very small windows render a bounded
// hint instead of overflowing the alt screen or breaking mouse coordinates.
func TestTinyTerminalShowsHint(t *testing.T) {
	ts := newTestServer(t)
	sizes := []struct{ w, h int }{
		{12, 3}, {30, 8}, {39, 11}, {10, 20}, {39, 24},
	}
	for _, size := range sizes {
		app, _ := newTestApp(t, ts)
		app.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		view := app.View()
		lines := strings.Split(view, "\n")
		if len(lines) != size.h {
			t.Errorf("%dx%d: view height %d, want %d", size.w, size.h, len(lines), size.h)
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > size.w {
				t.Errorf("%dx%d: line %d width %d: %q", size.w, size.h, i, w, line)
			}
		}
		// Mouse events must be ignored rather than mapped to a hidden layout.
		app.Update(tea.MouseMsg{X: 1, Y: 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	}
}
