package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"neoyunhu/internal/api"
)

// openGroupOverlay opens the group profile overlay on the selected group
// conversation and injects a loaded group, so tests do not depend on the mock
// server's group endpoints.
func openGroupOverlay(t *testing.T, app *App) {
	t.Helper()
	app.chat.focus = focusMessages
	if conv := app.chat.selectedConv(); conv == nil || conv.ChatID != testGroupChatID {
		t.Fatalf("expected group conversation to be selected, got %+v", conv)
	}
	sendKeyRunes(t, app, 'i')
	if app.chat.overlay != overlayGroupInfo {
		t.Fatalf("overlay = %v, want group info", app.chat.overlay)
	}
	app.chat.overlayLoading = false
	app.chat.groupInfo = &api.GroupInfo{
		GroupID:      testGroupChatID,
		Name:         "测试群",
		Owner:        "someone-else",
		Headcount:    3,
		CategoryName: "技术-IT/互联网",
	}
	app.chat.groupTotal = 3
	app.chat.groupInfoMenuIndex = 0
}

func groupMenuIndex(t *testing.T, app *App, kind groupMenuKind) int {
	t.Helper()
	for i, item := range app.chat.groupMenuItems() {
		if item.kind == kind {
			return i
		}
	}
	t.Fatalf("menu item %v missing: %+v", kind, app.chat.groupMenuItems())
	return -1
}

func activateGroupMenu(t *testing.T, app *App, kind groupMenuKind) tea.Cmd {
	t.Helper()
	app.chat.groupInfoMenuIndex = groupMenuIndex(t, app, kind)
	return sendKey(t, app, tea.KeyEnter)
}

func sendSpace(t *testing.T, app *App) tea.Cmd {
	t.Helper()
	return sendKeyRunes(t, app, ' ')
}

// TestGroupProfileIdentityAndMenu checks the first-level page shows the current
// identity and that menu entries depend on it (owner > admin > member).
func TestGroupProfileIdentityAndMenu(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openGroupOverlay(t, app)

	// Owner sees everything, but leaves via dissolve instead of "leave group".
	app.chat.groupInfo.PermissionLevel = 100
	app.chat.groupInfo.Owner = testUserID
	ownerView := app.View()
	for _, want := range []string{"[群主]", "群成员", "消息类型限制", "高级管理", "机器人列表", "机器人指令管理", "解散群聊"} {
		if !strings.Contains(ownerView, want) {
			t.Errorf("owner view missing %q:\n%s", want, ownerView)
		}
	}
	if strings.Contains(ownerView, "退出群聊") {
		t.Errorf("owner view should not offer 退出群聊:\n%s", ownerView)
	}
	if menuIndex := groupMenuIndex(t, app, groupMenuDismiss); menuIndex < 0 {
		t.Fatal("owner menu has no dismiss entry")
	}

	// Admin manages the group but cannot dissolve it or transfer ownership.
	app.chat.groupInfo.PermissionLevel = 2
	app.chat.groupInfo.Owner = "someone-else"
	adminView := app.View()
	for _, want := range []string{"[管理员]", "消息类型限制", "高级管理"} {
		if !strings.Contains(adminView, want) {
			t.Errorf("admin view missing %q:\n%s", want, adminView)
		}
	}
	for _, notWant := range []string{"解散群聊", "机器人指令管理"} {
		if strings.Contains(adminView, notWant) {
			t.Errorf("admin view should not show %q:\n%s", notWant, adminView)
		}
	}

	// Members only see the read-only entries plus leave.
	app.chat.groupInfo.PermissionLevel = 0
	memberView := app.View()
	for _, want := range []string{"[成员]", "机器人列表", "退出群聊"} {
		if !strings.Contains(memberView, want) {
			t.Errorf("member view missing %q:\n%s", want, memberView)
		}
	}
	for _, notWant := range []string{"消息类型限制", "高级管理", "解散群聊", "机器人指令管理"} {
		if strings.Contains(memberView, notWant) {
			t.Errorf("member view should not show %q:\n%s", notWant, memberView)
		}
	}
}

// TestGroupMessageTypeLimitPage exercises the second-level message type page:
// toggling checkboxes and saving the selection.
func TestGroupMessageTypeLimitPage(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openGroupOverlay(t, app)
	app.chat.groupInfo.PermissionLevel = 100

	if cmd := activateGroupMenu(t, app, groupMenuMsgType); cmd != nil {
		t.Fatal("opening the message type page should not issue a command")
	}
	if app.chat.overlay != overlayGroupMsgType {
		t.Fatalf("overlay = %v, want message type limit", app.chat.overlay)
	}
	if got := len(app.chat.groupMsgTypes); got != len(groupMsgTypeOptions) {
		t.Fatalf("initial selection = %d types, want all %d", got, len(groupMsgTypeOptions))
	}

	// Unchecking "全部" clears every type; saving must refuse an empty list.
	sendSpace(t, app)
	if got := len(app.chat.groupMsgTypes); got != 0 {
		t.Fatalf("selection after unchecking all = %d, want 0", got)
	}
	if cmd := sendKeyRunes(t, app, 's'); cmd != nil {
		t.Fatal("saving an empty selection should not issue a command")
	}
	if !strings.Contains(app.chat.overlayErr, "至少选择一种") {
		t.Fatalf("empty selection error = %q", app.chat.overlayErr)
	}

	// Re-check everything, then disable the text type only.
	sendKeyRunes(t, app, 'a')
	if len(app.chat.groupMsgTypes) != len(groupMsgTypeOptions) {
		t.Fatalf("select-all = %d types", len(app.chat.groupMsgTypes))
	}
	sendKey(t, app, tea.KeyDown) // move to the first real type
	sendSpace(t, app)
	selected := app.chat.groupMsgTypes
	if len(selected) != len(groupMsgTypeOptions)-1 {
		t.Fatalf("selection = %v, want all but the text type", selected)
	}
	for _, id := range selected {
		if id == 1 {
			t.Fatal("text message type should be unchecked")
		}
	}
	if cmd := sendKeyRunes(t, app, 's'); cmd == nil {
		t.Fatal("saving the selection should issue a command")
	}
	if !app.chat.overlayLoading {
		t.Fatal("saving should set the loading flag")
	}

	// The completion message returns to the group info page.
	app.Update(groupActionDoneMsg{action: "msg-types"})
	if app.chat.overlay != overlayGroupInfo {
		t.Fatalf("overlay after save = %v, want group info", app.chat.overlay)
	}
}

// TestGroupAdvancedPage checks the advanced management page and that the owner
// sees the transfer-owner entry with a clear "not supported" message.
func TestGroupAdvancedPage(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openGroupOverlay(t, app)
	app.chat.groupInfo.PermissionLevel = 100
	app.chat.groupInfo.Owner = testUserID

	activateGroupMenu(t, app, groupMenuAdvanced)
	if app.chat.overlay != overlayGroupAdvanced {
		t.Fatalf("overlay = %v, want advanced", app.chat.overlay)
	}
	items := app.chat.groupAdvancedItems()
	if len(items) != 3 || items[2].kind != groupAdvancedTransferOwner {
		t.Fatalf("owner advanced items = %+v", items)
	}

	// Toggling hide-members issues an edit request.
	app.chat.groupAdvancedIndex = 0
	if cmd := sendKey(t, app, tea.KeyEnter); cmd == nil {
		t.Fatal("toggling hide-members should issue a command")
	}
	if !app.chat.overlayLoading {
		t.Fatal("toggling should set the loading flag")
	}
	app.chat.overlayLoading = false

	// Transfer owner opens the member picker and asks for confirmation.
	app.chat.groupAdvancedIndex = 2
	if cmd := sendKey(t, app, tea.KeyEnter); cmd == nil {
		t.Fatal("opening the transfer page should issue a members command")
	}
	if app.chat.overlay != overlayGroupTransfer || !app.chat.overlayLoading {
		t.Fatalf("transfer page state: overlay=%v loading=%v",
			app.chat.overlay, app.chat.overlayLoading)
	}
	app.Update(groupInfoLoadedMsg{
		members: []api.GroupMember{
			{UserID: testUserID, Name: "我", PermissionLevel: 100},
			{UserID: "u-2", Name: "小明"},
		},
		total: 2,
		page:  1,
	})
	if len(app.chat.groupMembers) != 2 {
		t.Fatalf("members = %d, want 2", len(app.chat.groupMembers))
	}

	// Transferring to yourself is rejected before opening the confirmation.
	app.chat.groupTransferIndex = 0
	if cmd := sendKey(t, app, tea.KeyEnter); cmd != nil {
		t.Fatal("transferring to yourself should not issue a command")
	}
	if !strings.Contains(app.chat.overlayErr, "自己") {
		t.Fatalf("self transfer error = %q", app.chat.overlayErr)
	}

	// Selecting another member opens the confirmation page.
	app.chat.groupTransferIndex = 1
	if cmd := sendKey(t, app, tea.KeyEnter); cmd != nil {
		t.Fatal("selecting a target should only open the confirmation page")
	}
	if app.chat.overlay != overlayGroupConfirm || app.chat.groupConfirmKind != groupConfirmTransferOwner {
		t.Fatalf("confirm page: overlay=%v kind=%v", app.chat.overlay, app.chat.groupConfirmKind)
	}
	view := app.View()
	for _, want := range []string{"转让群主", "小明", "不可撤销"} {
		if !strings.Contains(view, want) {
			t.Errorf("transfer confirmation missing %q:\n%s", want, view)
		}
	}

	// Confirming issues the transfer request.
	if cmd := sendKey(t, app, tea.KeyEnter); cmd == nil {
		t.Fatal("confirming the transfer should issue a command")
	}
	if !app.chat.overlayLoading {
		t.Fatal("transfer should set the loading flag")
	}
	app.Update(groupActionDoneMsg{action: "transfer-owner"})
	if app.chat.overlay != overlayGroupInfo {
		t.Fatalf("overlay after transfer = %v, want group info", app.chat.overlay)
	}
	if !strings.Contains(app.chat.okText, "转让群主") {
		t.Fatalf("okText = %q", app.chat.okText)
	}
}

// TestGroupBotAndPermissionPages covers the bot list (second level) and one
// bot's permission page (third level).
func TestGroupBotAndPermissionPages(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openGroupOverlay(t, app)
	app.chat.groupInfo.PermissionLevel = 100

	activateGroupMenu(t, app, groupMenuBots)
	if app.chat.overlay != overlayGroupBots {
		t.Fatalf("overlay = %v, want bots", app.chat.overlay)
	}
	app.Update(groupBotsLoadedMsg{bots: []api.GroupBot{
		{BotID: "b1", Name: "PRTS"},
		{BotID: "b2", Name: "Neoyunhu CI"},
	}})
	if len(app.chat.groupBots) != 2 {
		t.Fatalf("bots = %+v", app.chat.groupBots)
	}
	view := app.View()
	for _, want := range []string{"机器人列表", "PRTS", "Neoyunhu CI"} {
		if !strings.Contains(view, want) {
			t.Errorf("bot page missing %q:\n%s", want, view)
		}
	}

	// Enter opens the third-level permission page and loads the permissions.
	if cmd := sendKey(t, app, tea.KeyEnter); cmd == nil {
		t.Fatal("opening bot permissions should issue a command")
	}
	if app.chat.overlay != overlayGroupBotPerms || app.chat.groupBotPermsBotID != "b1" {
		t.Fatalf("bot permission page state: overlay=%v bot=%q", app.chat.overlay, app.chat.groupBotPermsBotID)
	}
	app.Update(groupBotPermsLoadedMsg{perms: api.GroupBotPermissions{AllowGagMember: true}})
	if !app.chat.groupBotPerms.AllowGagMember {
		t.Fatal("bot permissions were not applied")
	}
	view = app.View()
	for _, want := range []string{"PRTS", "权限管理", "允许修改群信息", "允许禁言用户", "允许移除群成员", "允许控制标签组"} {
		if !strings.Contains(view, want) {
			t.Errorf("bot permission page missing %q:\n%s", want, view)
		}
	}

	// Toggling a permission saves immediately.
	if cmd := sendSpace(t, app); cmd == nil {
		t.Fatal("toggling a bot permission should issue a command")
	}
	if !app.chat.groupBotPerms.AllowEditGroupInfo {
		t.Fatal("permission checkbox did not toggle")
	}

	// Esc walks back to the bot list, then to the group menu.
	sendKey(t, app, tea.KeyEsc)
	if app.chat.overlay != overlayGroupBots {
		t.Fatalf("overlay after Esc = %v, want bots", app.chat.overlay)
	}

	// Removing a bot asks for confirmation first.
	if cmd := sendKeyRunes(t, app, 'd'); cmd != nil {
		t.Fatal("removing a bot should only open the confirmation page")
	}
	if app.chat.overlay != overlayGroupConfirm || app.chat.groupConfirmKind != groupConfirmRemoveBot {
		t.Fatalf("confirm page state: overlay=%v kind=%v", app.chat.overlay, app.chat.groupConfirmKind)
	}
	sendKey(t, app, tea.KeyEsc)
	if app.chat.overlay != overlayGroupBots {
		t.Fatalf("overlay after cancelling = %v, want bots", app.chat.overlay)
	}
}

// TestGroupInstructionPage checks the second-level instruction management page.
func TestGroupInstructionPage(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openGroupOverlay(t, app)
	app.chat.groupInfo.PermissionLevel = 100

	activateGroupMenu(t, app, groupMenuInstructions)
	if app.chat.overlay != overlayGroupInstructions {
		t.Fatalf("overlay = %v, want instructions", app.chat.overlay)
	}
	app.Update(groupInstructionsLoadedMsg{instructions: []api.GroupInstruction{
		{ID: 1, BotID: "b1", BotName: "PRTS", Name: "添加", Auth: 3},
		{ID: 2, BotID: "b1", BotName: "PRTS", Name: "移除", Auth: 1},
	}})
	view := app.View()
	for _, want := range []string{"机器人指令管理", "添加", "移除", "群主管理员可用", "所有人禁用"} {
		if !strings.Contains(view, want) {
			t.Errorf("instruction page missing %q:\n%s", want, view)
		}
	}
	sendKey(t, app, tea.KeyEsc)
	if app.chat.overlay != overlayGroupInfo {
		t.Fatalf("overlay after Esc = %v, want group info", app.chat.overlay)
	}
}

// TestGroupLeaveConfirmation checks that leaving a group requires confirmation,
// and that the first Esc cancels without leaving the overlay.
func TestGroupLeaveConfirmation(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openGroupOverlay(t, app)

	activateGroupMenu(t, app, groupMenuLeave)
	if app.chat.overlay != overlayGroupConfirm || app.chat.groupConfirmKind != groupConfirmLeave {
		t.Fatalf("confirm state: overlay=%v kind=%v", app.chat.overlay, app.chat.groupConfirmKind)
	}
	if !strings.Contains(app.View(), "确定退出该群聊") {
		t.Fatal("leave confirmation prompt missing")
	}
	sendKey(t, app, tea.KeyEsc)
	if app.chat.overlay != overlayGroupInfo {
		t.Fatalf("overlay after cancel = %v, want group info", app.chat.overlay)
	}

	activateGroupMenu(t, app, groupMenuLeave)
	if cmd := sendKey(t, app, tea.KeyEnter); cmd == nil {
		t.Fatal("confirming leave should issue a command")
	}
	if !app.chat.overlayLoading {
		t.Fatal("leaving should set the loading flag")
	}
}

// TestGroupMsgTypeLimitDisabledTypes checks that limited_msg_type (which lists
// the *disabled* wire type names) is converted into allowed checkboxes, and
// that saving sends the complement back as names.
func TestGroupMsgTypeLimitDisabledTypes(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openGroupOverlay(t, app)
	app.chat.groupInfo.PermissionLevel = 100
	app.chat.groupInfo.LimitedMsgType = "text,image"

	activateGroupMenu(t, app, groupMenuMsgType)
	if got := len(app.chat.groupMsgTypes); got != len(groupMsgTypeOptions)-2 {
		t.Fatalf("allowed types = %d, want %d", got, len(groupMsgTypeOptions)-2)
	}
	for _, id := range app.chat.groupMsgTypes {
		if id == 1 || id == 2 {
			t.Fatalf("type %d should be disabled", id)
		}
	}
	if got := app.chat.groupDisabledMsgTypeNames(); strings.Join(got, ",") != "text,image" {
		t.Fatalf("disabled names = %v", got)
	}
	if got := groupMsgTypeSummary(""); got != "全部允许" {
		t.Fatalf("empty summary = %q", got)
	}
	if got := groupMsgTypeSummary("text,image"); got != "已限制 2 项" {
		t.Fatalf("disabled summary = %q", got)
	}
	if parsed := parseGroupMsgTypes("1,2"); len(parsed) != 2 || parsed[0] != 1 || parsed[1] != 2 {
		t.Fatalf("numeric fallback = %v", parsed)
	}
}

// TestGroupLocalClearConfirmation checks the local "clear chat records" action.
func TestGroupLocalClearConfirmation(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openGroupOverlay(t, app)
	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	app.chat.messages[conv.ChatID] = []api.Message{{MsgID: "m1"}}

	activateGroupMenu(t, app, groupMenuClearLocal)
	if cmd := sendKey(t, app, tea.KeyEnter); cmd != nil {
		t.Fatal("clearing local history should not issue a command")
	}
	if len(app.chat.messages[conv.ChatID]) != 0 {
		t.Fatal("local message history was not cleared")
	}
	if !strings.Contains(app.chat.okText, "清空") {
		t.Fatalf("okText = %q", app.chat.okText)
	}
}
