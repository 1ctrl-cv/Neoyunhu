package tui

import (
	"testing"

	"yhchat-tui/internal/api"
)

// TestChatSendResultAppliesOffScreen guards the regression where switching to
// another section while a message was being sent permanently stuck sending.
func TestChatSendResultAppliesOffScreen(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.screen = screenContacts
	app.chat.sending = true
	app.Update(messageSentMsg{chatID: testGroupChatID, msgID: "srv-sent-1", text: "离线发送的结果"})
	if app.chat.sending {
		t.Fatal("sending flag was not cleared after switching sections")
	}
}

// TestOlderMessagesResultAppliesOffScreen is the same regression for history
// pagination: leaving the chat page used to leave loadingOlder stuck forever.
func TestOlderMessagesResultAppliesOffScreen(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.screen = screenContacts
	app.chat.loadingOlder = true
	app.Update(olderMessagesLoadedMsg{
		chatID:   testGroupChatID,
		messages: []api.Message{{MsgID: "old-page-1", ContentType: api.ContentTypeText, Content: api.MessageContent{Text: "更早"}}},
	})
	if app.chat.loadingOlder {
		t.Fatal("loadingOlder was not cleared after switching sections")
	}
}

// TestCommunityResultAppliesOffScreen checks that community loads still clear
// their loading state when the user navigates away in the meantime.
func TestCommunityResultAppliesOffScreen(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.screen = screenChat
	app.community.selectedBa = &api.Community{ID: 1}
	app.community.loading = true
	app.Update(postsLoadedMsg{baID: 1, page: 1, posts: []api.Post{{ID: 1, Title: "文章"}}})
	if app.community.loading {
		t.Fatal("community loading flag was not cleared")
	}
}

// TestContactsResultAppliesOffScreen checks the same for contact processing.
func TestContactsResultAppliesOffScreen(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.screen = screenChat
	app.contacts.processing = true
	app.Update(requestHandledMsg{action: "通过申请"})
	if app.contacts.processing {
		t.Fatal("contacts processing flag was not cleared")
	}
}
