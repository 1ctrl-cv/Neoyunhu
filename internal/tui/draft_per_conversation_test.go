package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"yhchat-tui/internal/api"
)

// TestDraftAndQuoteArePerConversation guards against unsent text and a quote
// following the user into another conversation.
func TestDraftAndQuoteArePerConversation(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.focus = focusConversations
	first := app.chat.selectedConv()
	if first == nil {
		t.Fatal("no conversation selected")
	}
	firstID := first.ChatID
	app.chat.input.SetValue("第一个会话的草稿")
	app.chat.quoteMsg = &api.Message{MsgID: "gm-1", ContentType: api.ContentTypeText}

	sendKey(t, app, tea.KeyDown)
	second := app.chat.selectedConv()
	if second == nil || second.ChatID == firstID {
		t.Fatalf("selection did not move: %+v", second)
	}
	if app.chat.quoteMsg != nil {
		t.Fatal("quote leaked into the next conversation")
	}
	if got := app.chat.input.Value(); got != "" {
		t.Fatalf("input leaked into the next conversation: %q", got)
	}

	sendKey(t, app, tea.KeyUp)
	if conv := app.chat.selectedConv(); conv == nil || conv.ChatID != firstID {
		t.Fatalf("selection did not return: %+v", conv)
	}
	if got := app.chat.input.Value(); got != "第一个会话的草稿" {
		t.Fatalf("draft was not restored: %q", got)
	}
}
