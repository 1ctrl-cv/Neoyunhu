package tui

import (
	"testing"

	"yhchat-tui/internal/api"
)

// TestDraftSyncSendsEveryChange guards the regression where a 900ms throttle
// swallowed the final keystrokes (draft looked stale on other devices).
func TestDraftSyncSendsEveryChange(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.ws = api.NewWSClient("http://example.invalid", api.WSLoginInfo{DeviceID: "dev-1"})
	app.chat.draftChatID = "chat-draft-1"

	app.chat.input.SetValue("h")
	if cmd := app.chat.maybeSyncDraft(); cmd == nil {
		t.Fatal("first keystroke did not schedule a draft update")
	}
	app.chat.input.SetValue("he")
	if cmd := app.chat.maybeSyncDraft(); cmd == nil {
		t.Fatal("second keystroke immediately after the first was throttled")
	}
	app.chat.input.SetValue("he")
	if cmd := app.chat.maybeSyncDraft(); cmd != nil {
		t.Fatal("identical draft content should not be sent twice")
	}
}
