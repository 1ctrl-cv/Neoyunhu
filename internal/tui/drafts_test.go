package tui

import (
	"testing"

	"yhchat-tui/internal/api"
)

// TestRemoteDraftEventStoresDraft guards against assigning into the nil drafts
// map: a draft_input push from another device used to panic the whole TUI.
func TestRemoteDraftEventStoresDraft(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	if app.chat.drafts == nil {
		t.Fatal("chat model drafts map is nil")
	}

	raw := pbString(nil, 1, "chat-other")
	raw = pbString(raw, 2, "来自另一台设备的草稿")
	app.Update(wsEventMsg{event: api.WSEvent{Kind: api.WSEventDraft, Raw: raw}})

	if got := app.chat.drafts["chat-other"]; got != "来自另一台设备的草稿" {
		t.Fatalf("stored draft = %q", got)
	}
}
