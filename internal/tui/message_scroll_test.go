package tui

import (
	"strings"
	"testing"

	"yhchat-tui/internal/api"
)

// TestSelectionMarkerForOwnAndRecalledMessages verifies the left selection bar
// is rendered for own messages and special (recalled) messages too.
func TestSelectionMarkerForOwnAndRecalledMessages(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	app.chat.messages[conv.ChatID] = append(app.chat.messages[conv.ChatID],
		api.Message{
			MsgID:       "own-marker",
			Direction:   "right",
			Sender:      api.Sender{ID: testUserID, Name: "群内昵称"},
			ContentType: api.ContentTypeText,
			Content:     api.MessageContent{Text: "自己的消息"},
			TimestampMs: 1710000099000,
		},
		api.Message{
			MsgID:       "recalled-marker",
			Direction:   "left",
			Sender:      api.Sender{ID: testUserID, Name: "小明"},
			Recalled:    true,
			ContentType: api.ContentTypeText,
			TimestampMs: 1710000100000,
		},
	)
	app.chat.invalidateMessageLines()

	history := app.chat.messages[conv.ChatID]
	ownIndex := len(history) - 2
	recalledIndex := len(history) - 1

	app.chat.selectedMsg = ownIndex
	lines, starts := app.chat.buildMessageLines(conv, app.chat.chatWidth())
	if !strings.Contains(lines[starts[ownIndex]], "▌") {
		t.Fatalf("own message has no selection marker: %q", lines[starts[ownIndex]])
	}

	app.chat.selectedMsg = recalledIndex
	lines, starts = app.chat.buildMessageLines(conv, app.chat.chatWidth())
	if !strings.Contains(lines[starts[recalledIndex]], "▌") {
		t.Fatalf("recalled message has no selection marker: %q", lines[starts[recalledIndex]])
	}
	if !strings.Contains(lines[starts[recalledIndex]], "撤回") {
		t.Fatalf("recalled tip text missing: %q", lines[starts[recalledIndex]])
	}
}

// TestScrollLongMessageWhileFollowing verifies scrolling starts from the
// currently displayed bottom when follow mode is active.
func TestScrollLongMessageWhileFollowing(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	longText := strings.Repeat("跟随模式下滚动的长消息内容。\n", 80)
	app.chat.messages[conv.ChatID] = []api.Message{{
		MsgID:       "long-follow",
		Direction:   "left",
		Sender:      api.Sender{ID: testUserChatID, Name: "小明"},
		ContentType: api.ContentTypeText,
		Content:     api.MessageContent{Text: longText},
		TimestampMs: 1710000001000,
	}}
	app.chat.selectedMsg = 0
	app.chat.invalidateMessageLines()
	app.chat.msgFollow = true
	app.chat.msgOffset = 0

	if !app.chat.scrollSelectedMessage(-3) {
		t.Fatal("wheel up did not scroll the followed long message")
	}
	if app.chat.msgFollow {
		t.Fatal("follow mode should stop after scrolling up")
	}
	if app.chat.msgOffset == 0 {
		t.Fatal("scroll offset did not move from the bottom")
	}
}

func TestLongMessageCanBeScrolled(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	longText := strings.Repeat("这是一条很长的消息，用于测试滚动查看完整内容。\n", 60)
	app.chat.messages[conv.ChatID] = []api.Message{
		{
			MsgID:       "before-long",
			Direction:   "left",
			Sender:      api.Sender{ID: testUserChatID, Name: "小明"},
			ContentType: api.ContentTypeText,
			Content:     api.MessageContent{Text: "短消息"},
			TimestampMs: 1710000000000,
		},
		{
			MsgID:       "long-message",
			Direction:   "left",
			Sender:      api.Sender{ID: testUserChatID, Name: "小明"},
			ContentType: api.ContentTypeText,
			Content:     api.MessageContent{Text: longText},
			TimestampMs: 1710000001000,
		},
	}
	app.chat.selectedMsg = 1
	app.chat.invalidateMessageLines()
	app.chat.ensureSelectedVisible()

	lines := app.chat.messageLines()
	starts := app.chat.renderCache.starts
	start := starts[1]
	end := len(lines)
	height := app.chat.messageViewportHeight()
	if end-start <= height {
		t.Fatalf("test message is not taller than viewport (block %d lines, viewport %d)", end-start, height)
	}
	if app.chat.msgOffset != start {
		t.Fatalf("long message should start at its top: offset=%d start=%d", app.chat.msgOffset, start)
	}

	app.chat, _ = app.chat.handleMessagesKey("pgdown")
	if app.chat.selectedMsg != 1 {
		t.Fatalf("scrolling changed selected message to %d", app.chat.selectedMsg)
	}
	if app.chat.msgOffset <= start {
		t.Fatalf("pgdown did not scroll the long message: offset=%d start=%d", app.chat.msgOffset, start)
	}
	if app.chat.msgOffset > end-height {
		t.Fatalf("scroll offset exceeded block bottom: offset=%d max=%d", app.chat.msgOffset, end-height)
	}

	app.chat, _ = app.chat.handleMessagesKey("pgup")
	if app.chat.msgOffset >= end {
		t.Fatalf("pgup did not scroll back: offset=%d", app.chat.msgOffset)
	}
}
