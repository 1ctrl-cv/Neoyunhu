package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"neoyunhu/internal/api"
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

// TestGroupMembersAreSecondLevel checks that opening the group information page
// shows a menu first and the member list only after pressing Enter, and that Esc
// walks back from the member list to the menu before leaving the overlay.
func TestGroupMembersAreSecondLevel(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	app.chat.focus = focusMessages
	if conv := app.chat.selectedConv(); conv == nil || conv.ChatID != testGroupChatID {
		t.Fatalf("expected group conversation to be selected, got %+v", conv)
	}

	sendKeyRunes(t, app, 'i')
	if app.chat.overlay != overlayGroupInfo {
		t.Fatalf("overlay = %v, want group info", app.chat.overlay)
	}
	// The test server has no group endpoints; inject a loaded group instead.
	app.chat.groupInfo = &api.GroupInfo{GroupID: testGroupChatID, Name: "测试群", Headcount: 3, Owner: "群主"}
	app.chat.groupTotal = 3
	app.chat.overlayLoading = false

	view := app.View()
	if !strings.Contains(view, "群成员（3）") {
		t.Fatalf("first-level menu is missing the member entry:\n%s", view)
	}

	cmd := sendKey(t, app, tea.KeyEnter)
	if app.chat.overlay != overlayGroupMembers {
		t.Fatalf("overlay = %v, want group members", app.chat.overlay)
	}
	if !app.chat.overlayLoading {
		t.Fatal("member page did not start loading page 1")
	}
	_ = cmd // replaced by the deterministic load result below

	app.Update(groupInfoLoadedMsg{
		members: []api.GroupMember{
			{Name: "A", PermissionLevel: 100},
			{Name: "B", PermissionLevel: 2},
		},
		total: 2,
		page:  1,
	})
	if app.chat.overlayLoading {
		t.Fatal("loading flag was not cleared")
	}
	if len(app.chat.groupMembers) != 2 || app.chat.groupPage != 1 {
		t.Fatalf("members = %d, page = %d", len(app.chat.groupMembers), app.chat.groupPage)
	}
	view = app.View()
	for _, want := range []string{"群成员", "共 2 人", "A  群主", "B  管理员"} {
		if !strings.Contains(view, want) {
			t.Errorf("member page missing %q:\n%s", want, view)
		}
	}

	// Esc returns to the group info menu, not to the chat.
	sendKey(t, app, tea.KeyEsc)
	if app.chat.overlay != overlayGroupInfo {
		t.Fatalf("overlay = %v, want group info after Esc", app.chat.overlay)
	}
	sendKey(t, app, tea.KeyEsc)
	if app.chat.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none after second Esc", app.chat.overlay)
	}
}
