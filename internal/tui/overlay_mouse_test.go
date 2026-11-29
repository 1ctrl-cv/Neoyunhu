package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"neoyunhu/internal/api"
)

// clickBody sends a left click at body-local coordinates.
func clickBody(t *testing.T, app *App, localX, localY int) {
	t.Helper()
	app.Update(tea.MouseMsg{
		X:      localX + chromePadX,
		Y:      localY + 2,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
}

// TestOverlayMouseSelectsRenderedRow checks that overlay hit-testing uses the
// same row layout as rendering for forward, search and group-member lists.
func TestOverlayMouseSelectsRenderedRow(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	app.chat.focus = focusMessages

	// Forward overlay: title + preview, one row per conversation.
	sendKeyRunes(t, app, 'f')
	if app.chat.overlay != overlayForward {
		t.Fatalf("overlay = %v, want forward", app.chat.overlay)
	}
	if len(app.chat.forwardTargets) < 2 {
		t.Fatalf("need at least two forward targets, got %d", len(app.chat.forwardTargets))
	}
	clickBody(t, app, 10, 3) // row 1 of the list (top = 2)
	if app.chat.overlayIndex != 1 {
		t.Fatalf("forward selection = %d, want 1", app.chat.overlayIndex)
	}

	// Search overlay: two terminal rows per result.
	sendKey(t, app, tea.KeyEsc)
	app.chat.searchResults = []api.SearchResult{{}, {}}
	app.chat.openOverlay(overlaySearch)
	app.chat.overlayIndex = 0
	clickBody(t, app, 10, 2+2) // second result's first row
	if app.chat.overlayIndex != 1 {
		t.Fatalf("search selection = %d, want 1", app.chat.overlayIndex)
	}

	// Group members live on the second-level page; the list starts below the
	// page title and count row.
	sendKey(t, app, tea.KeyEsc)
	app.chat.overlay = overlayGroupMembers
	app.chat.groupInfo = &api.GroupInfo{GroupID: "g-1", Name: "测试群"}
	app.chat.groupMembers = []api.GroupMember{{Name: "A"}, {Name: "B"}, {Name: "C"}}
	app.chat.overlayIndex = 0
	header := app.chat.groupMembersHeaderLines()
	clickBody(t, app, 10, header+1)
	if app.chat.overlayIndex != 1 {
		t.Fatalf("group member selection = %d, want 1 (header %d)", app.chat.overlayIndex, header)
	}
}
