package tui

import (
	"errors"
	"testing"

	"yhchat-tui/internal/api"
)

// TestMessagesLoadedForOtherChatKeepsViewState ensures a late history response
// for a conversation the user already left does not reset the visible chat.
func TestMessagesLoadedForOtherChatKeepsViewState(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.selectedMsg = 1
	app.chat.msgFollow = false
	app.chat.msgOffset = 3
	app.Update(messagesLoadedMsg{chatID: testUserChatID, messages: []api.Message{
		{MsgID: "a", ContentType: api.ContentTypeText, Content: api.MessageContent{Text: "A"}},
		{MsgID: "b", ContentType: api.ContentTypeText, Content: api.MessageContent{Text: "B"}},
		{MsgID: "c", ContentType: api.ContentTypeText, Content: api.MessageContent{Text: "C"}},
	}})
	if app.chat.selectedMsg != 1 || app.chat.msgFollow || app.chat.msgOffset != 3 {
		t.Fatalf("view state changed for other chat: selected=%d follow=%v offset=%d",
			app.chat.selectedMsg, app.chat.msgFollow, app.chat.msgOffset)
	}
}

// TestOlderMessagesForOtherChatKeepsSelection checks the same for pagination.
func TestOlderMessagesForOtherChatKeepsSelection(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.selectedMsg = 2
	app.chat.msgOffset = 4
	app.Update(olderMessagesLoadedMsg{
		chatID:   testUserChatID,
		messages: []api.Message{{MsgID: "old-x", ContentType: api.ContentTypeText}},
	})
	if app.chat.selectedMsg != 2 || app.chat.msgOffset != 4 {
		t.Fatalf("selection moved by other chat's page: selected=%d offset=%d",
			app.chat.selectedMsg, app.chat.msgOffset)
	}
	if app.chat.loadingOlder {
		t.Fatal("loadingOlder was not reset")
	}
}

// TestMessagesLoadedKeepsWSMessages verifies that a history response does not
// wipe a realtime message that arrived while the request was in flight.
func TestMessagesLoadedKeepsWSMessages(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.Update(pushEvent(testGroupChatID, api.ChatTypeGroup, "ws-keep", testUserChatID, "小明", "请求期间到达"))
	app.Update(messagesLoadedMsg{chatID: testGroupChatID, messages: []api.Message{
		{MsgID: "gm-1", ContentType: api.ContentTypeText, Content: api.MessageContent{Text: "旧消息"}, TimestampMs: 1000, MsgSeq: 1},
	}})
	for _, message := range app.chat.messages[testGroupChatID] {
		if message.MsgID == "ws-keep" {
			return
		}
	}
	t.Fatalf("WS message was dropped by history load: %+v", app.chat.messages[testGroupChatID])
}

// TestSendResultDoesNotSwitchConversation verifies a send finishing after the
// user switched away does not move the conversation cursor back.
func TestSendResultDoesNotSwitchConversation(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.Update(messageSentMsg{chatID: testUserChatID, msgID: "sent-1", text: "发送结果"})
	if conv := app.chat.selectedConv(); conv == nil || conv.ChatID != testGroupChatID {
		t.Fatalf("selection moved to %+v", conv)
	}
}

// TestSendFailureRestoresTextInOriginalChat verifies a failed send for another
// conversation does not overwrite the text currently typed in the new one.
func TestSendFailureRestoresTextInOriginalChat(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.input.SetValue("正在输入的新消息")
	app.chat.pendingText = "失败的消息"
	app.chat.pendingChatID = testUserChatID
	app.Update(messageSentMsg{chatID: testUserChatID, err: errors.New("网络失败")})
	if got := app.chat.input.Value(); got != "正在输入的新消息" {
		t.Fatalf("input was overwritten: %q", got)
	}
	if got := app.chat.drafts[testUserChatID]; got != "失败的消息" {
		t.Fatalf("failed text not kept with original chat: %q", got)
	}
}
