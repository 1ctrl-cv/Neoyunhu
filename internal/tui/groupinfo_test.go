package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestGroupInfoOverlayKeysWithoutInfo guards the group-info overlay against
// nil-pointer panics while the group request is still in flight (or failed).
func TestGroupInfoOverlayKeysWithoutInfo(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.focus = focusMessages
	if conv := app.chat.selectedConv(); conv == nil || conv.ChatID != testGroupChatID {
		t.Fatalf("expected group conversation to be selected, got %+v", conv)
	}
	// Simulate a previous group page to make PgUp take the buggy branch.
	app.chat.groupPage = 2

	sendKeyRunes(t, app, 'i')
	if app.chat.overlay != overlayGroupInfo {
		t.Fatalf("overlay = %v, want group info", app.chat.overlay)
	}
	if app.chat.groupInfo != nil || app.chat.groupPage != 0 || app.chat.groupTotal != 0 {
		t.Fatalf("group state not reset: info=%v page=%d total=%d",
			app.chat.groupInfo, app.chat.groupPage, app.chat.groupTotal)
	}

	// All three keys used to dereference m.groupInfo without a nil check.
	sendKeyRunes(t, app, 'r')
	if !app.chat.overlayLoading {
		t.Fatal("retry did not start a load")
	}
	app.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	app.Update(tea.KeyMsg{Type: tea.KeyPgDown})
}
