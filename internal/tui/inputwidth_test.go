package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestTextInputWidthsAreInitialized guards the regression where widths were
// only set on render copies, so app/models never horizontally scrolled.
func TestTextInputWidthsAreInitialized(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)

	app.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	if app.login.email.Width <= 0 {
		t.Fatalf("login email width = %d", app.login.email.Width)
	}
	if app.chat.input.Width <= 0 || app.chat.search.Width <= 0 || app.chat.overlayInput.Width <= 0 {
		t.Fatalf("chat input widths = input:%d search:%d overlay:%d",
			app.chat.input.Width, app.chat.search.Width, app.chat.overlayInput.Width)
	}
	if app.community.commentInput.Width <= 0 || app.community.editorTitle.Width <= 0 {
		t.Fatalf("community input widths = comment:%d title:%d",
			app.community.commentInput.Width, app.community.editorTitle.Width)
	}
}
