package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"yhchat-tui/internal/api"
)

// TestOwnMessageUsesGroupNickname verifies own messages render the sender name
// (the group member nickname) instead of the generic "我".
func TestOwnMessageUsesGroupNickname(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	app.chat.messages[conv.ChatID] = append(app.chat.messages[conv.ChatID], api.Message{
		MsgID:       "own-nickname-1",
		Direction:   "right",
		Sender:      api.Sender{ID: testUserID, Name: "群内昵称"},
		ContentType: api.ContentTypeText,
		Content:     api.MessageContent{Text: "带昵称的消息"},
		TimestampMs: 1710000099000,
		MsgSeq:      999,
	})
	app.chat.invalidateMessageLines()
	view := app.View()
	if !strings.Contains(view, "群内昵称") {
		t.Fatalf("own message header does not show the group nickname\n%s", view)
	}
}

// TestPendingOwnMessageUsesGroupNickname verifies an optimistic message uses
// the group nickname already known from history until the server echo updates it.
func TestPendingOwnMessageUsesGroupNickname(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	app.chat.messages[conv.ChatID] = append(app.chat.messages[conv.ChatID], api.Message{
		MsgID:       "own-history-1",
		Direction:   "right",
		Sender:      api.Sender{ID: testUserID, Name: "群内昵称"},
		ContentType: api.ContentTypeText,
		Content:     api.MessageContent{Text: "旧消息"},
		TimestampMs: 1710000099000,
	})
	app.chat.focus = focusInput
	app.chat.input.Focus()
	app.chat.input.SetValue("新消息")
	sendKey(t, app, tea.KeyEnter)

	history := app.chat.messages[conv.ChatID]
	last := history[len(history)-1]
	if !last.Pending || last.Sender.Name != "群内昵称" {
		t.Fatalf("pending sender = %+v, want group nickname", last.Sender)
	}
}
