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

// TestRemoteDraftOverwritesCurrentComposer matches the official client: the
// server treats drafts as overwrite, so a draft for the open conversation
// replaces the composer content (without showing a notification).
func TestRemoteDraftOverwritesCurrentComposer(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	app.chat.draftChatID = conv.ChatID
	app.chat.input.SetValue("本地旧草稿")
	app.chat.okText = "上一条提示"

	raw := pbString(nil, 1, conv.ChatID)
	raw = pbString(raw, 2, "另一台设备的新草稿")
	app.Update(wsEventMsg{event: api.WSEvent{Kind: api.WSEventDraft, Raw: raw}})

	if got := app.chat.input.Value(); got != "另一台设备的新草稿" {
		t.Fatalf("input = %q", got)
	}
	if app.chat.okText == "已同步草稿" {
		t.Fatal("draft sync must not show a notification")
	}
}

// TestRemoteDraftDoesNotClobberActiveTyping keeps recently typed local text.
func TestRemoteDraftDoesNotClobberActiveTyping(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	app.chat.draftChatID = conv.ChatID
	app.chat.input.SetValue("正在输入")
	app.chat.lastInputAt = timeNow()

	raw := pbString(nil, 1, conv.ChatID)
	raw = pbString(raw, 2, "远端草稿")
	app.Update(wsEventMsg{event: api.WSEvent{Kind: api.WSEventDraft, Raw: raw}})

	if got := app.chat.input.Value(); got != "正在输入" {
		t.Fatalf("input was overwritten while typing: %q", got)
	}
	if got := app.chat.drafts[conv.ChatID]; got != "远端草稿" {
		t.Fatalf("remote draft not kept for later: %q", got)
	}
}

// TestRemoteDraftIgnoresOwnEcho prevents the server from resetting the cursor
// when it echoes our own inputInfo frame back.
func TestRemoteDraftIgnoresOwnEcho(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	app.chat.draftChatID = conv.ChatID
	app.chat.lastDraftSent = "刚发送的草稿"
	app.chat.lastDraftSentAt = timeNow()

	raw := pbString(nil, 1, conv.ChatID)
	raw = pbString(raw, 2, "刚发送的草稿")
	app.Update(wsEventMsg{event: api.WSEvent{Kind: api.WSEventDraft, Raw: raw}})

	if got := app.chat.input.Value(); got != "" {
		t.Fatalf("own draft echo was applied back: %q", got)
	}
}
