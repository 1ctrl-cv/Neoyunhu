package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestOverlayInputIsInitialized guards against calling Focus on the zero-value
// textinput model, which panicked as soon as any overlay was opened.
func TestOverlayInputIsInitialized(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.focus = focusMessages
	sendKeyRunes(t, app, 'f')
	if app.chat.overlay != overlayForward {
		t.Fatalf("overlay = %v, want forward", app.chat.overlay)
	}
	if !app.chat.overlayInput.Focused() {
		t.Fatal("overlay input should be focused")
	}
	// Esc closes the overlay again without touching the zero-value state.
	sendKey(t, app, tea.KeyEsc)
	if app.chat.overlay != overlayNone {
		t.Fatalf("overlay = %v after esc, want none", app.chat.overlay)
	}
}
