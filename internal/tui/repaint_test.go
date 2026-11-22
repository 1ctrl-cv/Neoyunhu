package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestResizeRequestsCleanRepaint ensures a real size change asks Bubble Tea for
// a fresh alt-screen paint (Windows leaves ghosts otherwise).
func TestResizeRequestsCleanRepaint(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 32})

	if _, cmd := app.Update(tea.WindowSizeMsg{Width: 90, Height: 24}); cmd == nil {
		t.Fatal("resize did not request a repaint")
	}
	if _, cmd := app.Update(tea.WindowSizeMsg{Width: 90, Height: 24}); cmd != nil {
		t.Fatal("unchanged size should not request another repaint")
	}
}

// TestCtrlLForcesRepaint verifies the manual recovery shortcut.
func TestCtrlLForcesRepaint(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	if _, cmd := app.Update(tea.KeyMsg{Type: tea.KeyCtrlL}); cmd == nil {
		t.Fatal("ctrl+l did not request a repaint")
	}
}
