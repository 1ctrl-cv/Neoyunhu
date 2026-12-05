package tui

// Group administration pages: the first-level group profile menu, plus the
// second-level pages for message type limits, advanced management, bot list and
// instruction management, and the third-level bot permission page.
//
// The first-level page mirrors the official client: group header, my in-group
// identity (群主 / 管理员 / 成员), and a menu whose entries depend on that
// identity. Only the actions backed by documented APIs are wired up; the
// "转让群主" entry (owner only) reports that the public API is not available.

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"neoyunhu/internal/api"
)

// groupConfirmKind identifies the destructive action awaiting confirmation.
type groupConfirmKind int

const (
	groupConfirmNone groupConfirmKind = iota
	groupConfirmLeave
	groupConfirmDismiss
	groupConfirmRemoveBot
	groupConfirmClearLocal
	groupConfirmTransferOwner
)

// groupMenuKind identifies one entry of the first-level group menu.
type groupMenuKind int

const (
	groupMenuMembers groupMenuKind = iota
	groupMenuMsgType
	groupMenuAdvanced
	groupMenuBots
	groupMenuInstructions
	groupMenuDirectJoin
	groupMenuHistoryMsg
	groupMenuPrivate
	groupMenuClearLocal
	groupMenuLeave
	groupMenuDismiss
)

// groupMenuItem is one rendered/selectable row of the first-level menu.
type groupMenuItem struct {
	kind  groupMenuKind
	label string
	value string
}

// groupMsgTypeOption is one allowed-message-type checkbox. ID mirrors the
// numeric content type for local bookkeeping; Name is the wire value used by
// the server's limited_msg_type field (which lists *disabled* type names).
type groupMsgTypeOption struct {
	ID    int32
	Name  string
	Label string
}

// groupMsgTypeOptions lists the message types offered by the official client's
// message type limit dialog (text/image/markdown/file/post/expression/html/video).
var groupMsgTypeOptions = []groupMsgTypeOption{
	{ID: 1, Name: "text", Label: "文本消息"},
	{ID: 2, Name: "image", Label: "图片消息"},
	{ID: 3, Name: "markdown", Label: "MARKDOWN消息"},
	{ID: 4, Name: "file", Label: "文件消息"},
	{ID: 6, Name: "post", Label: "帖子消息"},
	{ID: 7, Name: "expression", Label: "表情消息"},
	{ID: 8, Name: "html", Label: "HTML消息"},
	{ID: 10, Name: "video", Label: "视频消息"},
}

// groupAdvancedKind identifies one row of the advanced management page.
type groupAdvancedKind int

const (
	groupAdvancedHideMembers groupAdvancedKind = iota
	groupAdvancedDenyUpload
	groupAdvancedTransferOwner
)

// groupAdvancedItem is one row of the advanced management page.
type groupAdvancedItem struct {
	kind  groupAdvancedKind
	label string
	value string
}

// groupBotPermKind identifies one row of the bot permission page.
type groupBotPermKind int

const (
	groupBotPermEditInfo groupBotPermKind = iota
	groupBotPermGag
	groupBotPermRemove
	groupBotPermTags
)

// groupBotPermItem is one row of the bot permission page.
type groupBotPermItem struct {
	kind  groupBotPermKind
	label string
	value string
}

// ---------------------------------------------------------------------------
// messages / commands

type groupBotsLoadedMsg struct {
	bots []api.GroupBot
	err  error
}

type groupBotPermsLoadedMsg struct {
	perms api.GroupBotPermissions
	err   error
}

type groupInstructionsLoadedMsg struct {
	instructions []api.GroupInstruction
	err          error
}

// groupActionDoneMsg reports the result of a mutating request.
type groupActionDoneMsg struct {
	action string
	err    error
}

func groupEditCommand(client *api.Client, token string, edit api.GroupEdit) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return groupActionDoneMsg{action: "group-edit", err: client.EditGroup(ctx, token, edit)}
	}
}

func groupMsgTypeCommand(client *api.Client, token, groupID string, types []string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return groupActionDoneMsg{action: "msg-types", err: client.SetGroupMsgTypeLimit(ctx, token, groupID, types)}
	}
}

func groupStopUploadCommand(client *api.Client, token, groupID string, stop bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return groupActionDoneMsg{action: "group-edit", err: client.SetGroupStopMemberUpload(ctx, token, groupID, stop)}
	}
}

func groupLeaveCommand(client *api.Client, token, groupID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return groupActionDoneMsg{action: "leave-group", err: client.DeleteFriend(ctx, token, groupID, api.ChatTypeGroup)}
	}
}

func groupDismissCommand(client *api.Client, token, groupID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return groupActionDoneMsg{action: "dismiss-group", err: client.DismissGroup(ctx, token, groupID)}
	}
}

func groupTransferOwnerCommand(client *api.Client, token, groupID, userID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return groupActionDoneMsg{action: "transfer-owner", err: client.TransferGroupOwner(ctx, token, groupID, userID)}
	}
}

func groupBotsCommand(client *api.Client, token, groupID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		bots, err := client.GroupBots(ctx, token, groupID)
		return groupBotsLoadedMsg{bots: bots, err: err}
	}
}

func groupInstructionsCommand(client *api.Client, token, groupID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		instructions, err := client.GroupInstructions(ctx, token, groupID)
		return groupInstructionsLoadedMsg{instructions: instructions, err: err}
	}
}

func groupBotPermsCommand(client *api.Client, token, groupID, botID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		perms, err := client.GroupBotPermissions(ctx, token, groupID, botID)
		return groupBotPermsLoadedMsg{perms: perms, err: err}
	}
}

func groupBotPermsEditCommand(client *api.Client, token, groupID, botID string, perms api.GroupBotPermissions) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return groupActionDoneMsg{action: "bot-perms", err: client.EditGroupBotPermissions(ctx, token, groupID, botID, perms)}
	}
}

func groupRemoveBotCommand(client *api.Client, token, groupID, botID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return groupActionDoneMsg{action: "remove-bot", err: client.RemoveGroupBot(ctx, token, groupID, botID)}
	}
}

// ---------------------------------------------------------------------------
// state helpers

func isGroupOverlay(overlay chatOverlay) bool {
	switch overlay {
	case overlayGroupInfo, overlayGroupMembers, overlayGroupMsgType,
		overlayGroupAdvanced, overlayGroupTransfer, overlayGroupBots, overlayGroupBotPerms,
		overlayGroupInstructions, overlayGroupConfirm:
		return true
	}
	return false
}

// groupUserID returns the current account's user id (empty when unknown).
func (m mainWindowModel) groupUserID() string {
	if m.user != nil && m.user.Data != nil {
		return m.user.Data.ID
	}
	return ""
}

// groupIdentityLabel is the current account's role inside the open group.
func (m mainWindowModel) groupIdentityLabel() string {
	info := m.groupInfo
	if info == nil {
		return ""
	}
	userID := m.groupUserID()
	if info.PermissionLevel == 100 || (info.Owner != "" && info.Owner == userID) {
		return "群主"
	}
	if info.PermissionLevel == 2 {
		return "管理员"
	}
	for _, admin := range info.AdminIDs {
		if admin != "" && admin == userID {
			return "管理员"
		}
	}
	return "成员"
}

func (m mainWindowModel) groupIsOwner() bool { return m.groupIdentityLabel() == "群主" }
func (m mainWindowModel) groupCanManage() bool {
	identity := m.groupIdentityLabel()
	return identity == "群主" || identity == "管理员"
}

// groupMenuItems builds the first-level menu for the current identity.
func (m mainWindowModel) groupMenuItems() []groupMenuItem {
	info := m.groupInfo
	if info == nil {
		return nil
	}
	items := []groupMenuItem{
		{kind: groupMenuMembers, label: groupMembersMenuLabel(m.groupTotal)},
	}
	if m.groupCanManage() {
		items = append(items, groupMenuItem{kind: groupMenuMsgType, label: "消息类型限制", value: groupMsgTypeSummary(info.LimitedMsgType)})
	}
	items = append(items, groupMenuItem{kind: groupMenuBots, label: "机器人列表"})
	if m.groupIsOwner() {
		items = append(items, groupMenuItem{kind: groupMenuInstructions, label: "机器人指令管理"})
	}
	if m.groupCanManage() {
		items = append(items,
			groupMenuItem{kind: groupMenuDirectJoin, label: "进群免审核", value: toggleLabel(info.DirectJoin)},
			groupMenuItem{kind: groupMenuHistoryMsg, label: "历史消息", value: toggleLabel(info.HistoryMsg)},
			groupMenuItem{kind: groupMenuPrivate, label: "私有", value: toggleLabel(info.Private)},
			groupMenuItem{kind: groupMenuAdvanced, label: "高级管理"},
		)
	}
	items = append(items, groupMenuItem{kind: groupMenuClearLocal, label: "清空聊天记录"})
	if m.groupIsOwner() {
		items = append(items, groupMenuItem{kind: groupMenuDismiss, label: "解散群聊"})
	} else {
		items = append(items, groupMenuItem{kind: groupMenuLeave, label: "退出群聊"})
	}
	return items
}

func toggleLabel(on bool) string {
	if on {
		return "开"
	}
	return "关"
}

// groupMsgTypeSummary renders the compact summary shown next to the menu row.
// limited_msg_type lists the *disabled* types, so an empty value means every
// type is allowed.
func groupMsgTypeSummary(limited string) string {
	disabled := parseGroupMsgTypes(limited)
	if len(disabled) == 0 {
		return "全部允许"
	}
	return fmt.Sprintf("已限制 %d 项", len(disabled))
}

// parseGroupMsgTypes parses the comma separated limited_msg_type field. The
// wire format uses type names (text,image,...); numeric content types are also
// accepted for older servers/docs.
func parseGroupMsgTypes(value string) []int32 {
	var types []int32
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if id, ok := groupMsgTypeIDByName(part); ok {
			types = append(types, id)
			continue
		}
		var id int32
		if _, err := fmt.Sscanf(part, "%d", &id); err == nil && id > 0 {
			types = append(types, id)
		}
	}
	return types
}

// groupMsgTypeIDByName maps a wire message type name to its local id.
func groupMsgTypeIDByName(name string) (int32, bool) {
	for _, option := range groupMsgTypeOptions {
		if strings.EqualFold(option.Name, name) {
			return option.ID, true
		}
	}
	return 0, false
}

// groupMsgTypeChecked returns the checkbox state (allowed types) of the message
// type page. A nil selection means "all types allowed"; an empty (non-nil)
// selection means the user unchecked everything.
func (m mainWindowModel) groupMsgTypeChecked() map[int32]bool {
	selected := make(map[int32]bool, len(groupMsgTypeOptions))
	if m.groupMsgTypes == nil {
		for _, option := range groupMsgTypeOptions {
			selected[option.ID] = true
		}
		return selected
	}
	for _, id := range m.groupMsgTypes {
		selected[id] = true
	}
	return selected
}

// initGroupMsgTypes seeds the editable checkbox state from the group info:
// everything not listed in limited_msg_type is allowed.
func (m *mainWindowModel) initGroupMsgTypes() {
	disabled := make(map[int32]bool)
	if m.groupInfo != nil {
		for _, id := range parseGroupMsgTypes(m.groupInfo.LimitedMsgType) {
			disabled[id] = true
		}
	}
	allowed := make([]int32, 0, len(groupMsgTypeOptions))
	for _, option := range groupMsgTypeOptions {
		if !disabled[option.ID] {
			allowed = append(allowed, option.ID)
		}
	}
	m.groupMsgTypes = allowed
}

// setGroupMsgTypeChecked stores the checkbox state as an ordered id list.
func (m *mainWindowModel) setGroupMsgTypeChecked(selected map[int32]bool) {
	ids := make([]int32, 0, len(groupMsgTypeOptions))
	for _, option := range groupMsgTypeOptions {
		if selected[option.ID] {
			ids = append(ids, option.ID)
		}
	}
	m.groupMsgTypes = ids
}

// selectedGroupMsgTypeIDs returns the allowed type ids in display order.
func (m mainWindowModel) selectedGroupMsgTypeIDs() []int32 {
	selected := m.groupMsgTypeChecked()
	ids := make([]int32, 0, len(groupMsgTypeOptions))
	for _, option := range groupMsgTypeOptions {
		if selected[option.ID] {
			ids = append(ids, option.ID)
		}
	}
	return ids
}

// groupDisabledMsgTypeNames returns the disabled type names for the wire
// format, i.e. the complement of the checked (allowed) types.
func (m mainWindowModel) groupDisabledMsgTypeNames() []string {
	selected := m.groupMsgTypeChecked()
	names := make([]string, 0, len(groupMsgTypeOptions))
	for _, option := range groupMsgTypeOptions {
		if !selected[option.ID] {
			names = append(names, option.Name)
		}
	}
	return names
}

// groupAdvancedItems builds the advanced management rows for the current role.
func (m mainWindowModel) groupAdvancedItems() []groupAdvancedItem {
	info := m.groupInfo
	if info == nil {
		return nil
	}
	items := []groupAdvancedItem{
		{kind: groupAdvancedHideMembers, label: "隐藏群成员", value: toggleLabel(info.HideGroupMembers)},
		{kind: groupAdvancedDenyUpload, label: "禁止群成员上传群云盘", value: toggleLabel(info.DenyMembersUploadToGroupDisk)},
	}
	if m.groupIsOwner() {
		items = append(items, groupAdvancedItem{kind: groupAdvancedTransferOwner, label: "转让群主", value: ""})
	}
	return items
}

// groupBotPermItems builds the third-level permission rows.
func (m mainWindowModel) groupBotPermItems() []groupBotPermItem {
	perms := m.groupBotPerms
	return []groupBotPermItem{
		{kind: groupBotPermEditInfo, label: "允许修改群信息", value: toggleLabel(perms.AllowEditGroupInfo)},
		{kind: groupBotPermGag, label: "允许禁言用户", value: toggleLabel(perms.AllowGagMember)},
		{kind: groupBotPermRemove, label: "允许移除群成员", value: toggleLabel(perms.AllowRemoveMember)},
		{kind: groupBotPermTags, label: "允许控制标签组", value: toggleLabel(perms.AllowGroupTagManage)},
	}
}

// groupEditFromInfo snapshots the editable group settings (edit-group replaces
// the whole configuration, so every field must be sent).
func (m mainWindowModel) groupEditFromInfo() api.GroupEdit {
	info := m.groupInfo
	if info == nil {
		return api.GroupEdit{}
	}
	return api.GroupEdit{
		GroupID:          info.GroupID,
		Name:             info.Name,
		Introduction:     info.Introduction,
		AvatarURL:        info.AvatarURL,
		DirectJoin:       info.DirectJoin,
		HistoryMsg:       info.HistoryMsg,
		CategoryName:     info.CategoryName,
		CategoryID:       info.CategoryID,
		Private:          info.Private,
		HideGroupMembers: info.HideGroupMembers,
	}
}

// groupBotName returns the display name of the bot of the permission page.
func (m mainWindowModel) groupBotName() string {
	for _, bot := range m.groupBots {
		if bot.BotID == m.groupBotPermsBotID {
			return bot.Name
		}
	}
	return m.groupBotPermsBotID
}

// ---------------------------------------------------------------------------
// key handling

// handleGroupOverlayKey routes key presses for every group page.
func (m mainWindowModel) handleGroupOverlayKey(msg tea.KeyMsg) (mainWindowModel, tea.Cmd) {
	key := msg.String()
	switch m.overlay {
	case overlayGroupInfo:
		return m.handleGroupMenuKey(key)
	case overlayGroupMembers:
		return m.handleGroupMembersKey(key)
	case overlayGroupMsgType:
		return m.handleGroupMsgTypeKey(key)
	case overlayGroupAdvanced:
		return m.handleGroupAdvancedKey(key)
	case overlayGroupTransfer:
		return m.handleGroupTransferKey(key)
	case overlayGroupBots:
		return m.handleGroupBotsKey(key)
	case overlayGroupBotPerms:
		return m.handleGroupBotPermsKey(key)
	case overlayGroupInstructions:
		switch key {
		case "esc":
			m.overlay = overlayGroupInfo
			m.overlayErr = ""
			return m, nil
		case "up":
			if m.groupInstrIndex > 0 {
				m.groupInstrIndex--
			}
		case "down":
			if m.groupInstrIndex < len(m.groupInstructions)-1 {
				m.groupInstrIndex++
			}
		case "r":
			if m.groupInfo != nil {
				m.overlayLoading = true
				return m, groupInstructionsCommand(m.client, m.token, m.groupInfo.GroupID)
			}
		}
		return m, nil
	case overlayGroupConfirm:
		return m.handleGroupConfirmKey(key)
	}
	return m, m.closeOverlay()
}

func (m mainWindowModel) handleGroupMenuKey(key string) (mainWindowModel, tea.Cmd) {
	items := m.groupMenuItems()
	switch key {
	case "esc":
		return m, m.closeOverlay()
	case "up":
		if m.groupInfoMenuIndex > 0 {
			m.groupInfoMenuIndex--
		}
		return m, nil
	case "down":
		if m.groupInfoMenuIndex < len(items)-1 {
			m.groupInfoMenuIndex++
		}
		return m, nil
	case "r":
		groupID := ""
		if m.groupInfo != nil {
			groupID = m.groupInfo.GroupID
		} else if conv := m.selectedConv(); conv != nil {
			groupID = conv.ChatID
		}
		if groupID == "" {
			return m, nil
		}
		m.overlayLoading = true
		return m, loadGroupCommand(m.client, m.token, groupID)
	case "enter":
		if m.groupInfoMenuIndex < 0 || m.groupInfoMenuIndex >= len(items) || m.groupInfo == nil {
			return m, nil
		}
		item := items[m.groupInfoMenuIndex]
		switch item.kind {
		case groupMenuMembers:
			m.overlay = overlayGroupMembers
			m.overlayIndex = 0
			m.overlayErr = ""
			m.overlayLoading = true
			return m, loadGroupPageCommand(m.client, m.token, m.groupInfo.GroupID, 1)
		case groupMenuMsgType:
			m.overlay = overlayGroupMsgType
			m.groupMsgTypeIndex = 0
			m.overlayErr = ""
			m.initGroupMsgTypes()
			return m, nil
		case groupMenuAdvanced:
			m.overlay = overlayGroupAdvanced
			m.groupAdvancedIndex = 0
			m.overlayErr = ""
			return m, nil
		case groupMenuBots:
			m.overlay = overlayGroupBots
			m.groupBotIndex = 0
			m.overlayErr = ""
			m.overlayLoading = true
			return m, groupBotsCommand(m.client, m.token, m.groupInfo.GroupID)
		case groupMenuInstructions:
			m.overlay = overlayGroupInstructions
			m.groupInstrIndex = 0
			m.overlayErr = ""
			m.overlayLoading = true
			return m, groupInstructionsCommand(m.client, m.token, m.groupInfo.GroupID)
		case groupMenuDirectJoin, groupMenuHistoryMsg, groupMenuPrivate:
			edit := m.groupEditFromInfo()
			switch item.kind {
			case groupMenuDirectJoin:
				edit.DirectJoin = !edit.DirectJoin
			case groupMenuHistoryMsg:
				edit.HistoryMsg = !edit.HistoryMsg
			case groupMenuPrivate:
				edit.Private = !edit.Private
			}
			m.overlayLoading = true
			m.overlayErr = ""
			return m, groupEditCommand(m.client, m.token, edit)
		case groupMenuClearLocal:
			m.openGroupConfirm(groupConfirmClearLocal, overlayGroupInfo)
			return m, nil
		case groupMenuLeave:
			m.openGroupConfirm(groupConfirmLeave, overlayGroupInfo)
			return m, nil
		case groupMenuDismiss:
			m.openGroupConfirm(groupConfirmDismiss, overlayGroupInfo)
			return m, nil
		}
	}
	return m, nil
}

func (m mainWindowModel) handleGroupMembersKey(key string) (mainWindowModel, tea.Cmd) {
	switch key {
	case "esc":
		// Back to the group info menu instead of leaving the overlay.
		m.overlay = overlayGroupInfo
		m.overlayLoading = false
		m.overlayErr = ""
		return m, nil
	case "up":
		if m.overlayIndex > 0 {
			m.overlayIndex--
		}
	case "down":
		if m.overlayIndex < len(m.groupMembers)-1 {
			m.overlayIndex++
		}
	case "pgup":
		if m.groupInfo == nil || m.groupPage <= 1 {
			return m, nil
		}
		m.overlayLoading = true
		return m, loadGroupPageCommand(m.client, m.token, m.groupInfo.GroupID, m.groupPage-1)
	case "pgdown":
		if m.groupInfo == nil {
			return m, nil
		}
		hasMore := m.groupPage*50 < m.groupTotal ||
			(m.groupTotal <= 0 && len(m.groupMembers) == 50)
		if hasMore {
			m.overlayLoading = true
			return m, loadGroupPageCommand(m.client, m.token, m.groupInfo.GroupID, m.groupPage+1)
		}
	case "r":
		if m.groupInfo == nil {
			return m, nil
		}
		page := m.groupPage
		if page < 1 {
			page = 1
		}
		m.overlayLoading = true
		return m, loadGroupPageCommand(m.client, m.token, m.groupInfo.GroupID, page)
	}
	return m, nil
}

func (m mainWindowModel) handleGroupMsgTypeKey(key string) (mainWindowModel, tea.Cmd) {
	if m.groupInfo == nil {
		return m, nil
	}
	rows := len(groupMsgTypeOptions) + 1 // "全部" + one row per type
	selected := m.groupMsgTypeChecked()
	switch key {
	case "esc":
		m.overlay = overlayGroupInfo
		m.overlayErr = ""
		return m, nil
	case "up":
		if m.groupMsgTypeIndex > 0 {
			m.groupMsgTypeIndex--
		}
	case "down":
		if m.groupMsgTypeIndex < rows-1 {
			m.groupMsgTypeIndex++
		}
	case " ", "enter":
		if m.groupMsgTypeIndex == 0 {
			all := len(selected) == len(groupMsgTypeOptions)
			for _, option := range groupMsgTypeOptions {
				selected[option.ID] = !all
			}
		} else {
			option := groupMsgTypeOptions[m.groupMsgTypeIndex-1]
			selected[option.ID] = !selected[option.ID]
		}
		m.setGroupMsgTypeChecked(selected)
	case "a":
		all := len(selected) == len(groupMsgTypeOptions)
		for _, option := range groupMsgTypeOptions {
			selected[option.ID] = !all
		}
		m.setGroupMsgTypeChecked(selected)
	case "s":
		ids := m.selectedGroupMsgTypeIDs()
		if len(ids) == 0 {
			m.overlayErr = "至少选择一种消息类型"
			return m, nil
		}
		m.overlayLoading = true
		m.overlayErr = ""
		return m, groupMsgTypeCommand(m.client, m.token, m.groupInfo.GroupID, m.groupDisabledMsgTypeNames())
	}
	return m, nil
}

func (m mainWindowModel) handleGroupAdvancedKey(key string) (mainWindowModel, tea.Cmd) {
	items := m.groupAdvancedItems()
	switch key {
	case "esc":
		m.overlay = overlayGroupInfo
		m.overlayErr = ""
		return m, nil
	case "up":
		if m.groupAdvancedIndex > 0 {
			m.groupAdvancedIndex--
		}
	case "down":
		if m.groupAdvancedIndex < len(items)-1 {
			m.groupAdvancedIndex++
		}
	case " ", "enter":
		if m.groupInfo == nil || m.groupAdvancedIndex < 0 || m.groupAdvancedIndex >= len(items) {
			return m, nil
		}
		switch items[m.groupAdvancedIndex].kind {
		case groupAdvancedHideMembers:
			edit := m.groupEditFromInfo()
			edit.HideGroupMembers = !edit.HideGroupMembers
			m.overlayLoading = true
			m.overlayErr = ""
			return m, groupEditCommand(m.client, m.token, edit)
		case groupAdvancedDenyUpload:
			m.overlayLoading = true
			m.overlayErr = ""
			return m, groupStopUploadCommand(m.client, m.token, m.groupInfo.GroupID, !m.groupInfo.DenyMembersUploadToGroupDisk)
		case groupAdvancedTransferOwner:
			m.overlay = overlayGroupTransfer
			m.groupTransferIndex = 0
			m.groupTransferUserID = ""
			m.groupTransferUserName = ""
			m.overlayErr = ""
			m.overlayLoading = true
			return m, loadGroupPageCommand(m.client, m.token, m.groupInfo.GroupID, 1)
		}
	}
	return m, nil
}

// handleGroupTransferKey moves the member selection on the "transfer owner"
// page and asks for confirmation before sending the request.
func (m mainWindowModel) handleGroupTransferKey(key string) (mainWindowModel, tea.Cmd) {
	if m.groupInfo == nil {
		return m, nil
	}
	switch key {
	case "esc":
		m.overlay = overlayGroupAdvanced
		m.overlayLoading = false
		m.overlayErr = ""
		return m, nil
	case "up":
		if m.groupTransferIndex > 0 {
			m.groupTransferIndex--
		}
	case "down":
		if m.groupTransferIndex < len(m.groupMembers)-1 {
			m.groupTransferIndex++
		}
	case "pgup":
		if m.groupPage <= 1 {
			return m, nil
		}
		m.groupTransferIndex = 0
		m.overlayLoading = true
		return m, loadGroupPageCommand(m.client, m.token, m.groupInfo.GroupID, m.groupPage-1)
	case "pgdown":
		hasMore := m.groupPage*50 < m.groupTotal ||
			(m.groupTotal <= 0 && len(m.groupMembers) == 50)
		if !hasMore {
			return m, nil
		}
		m.groupTransferIndex = 0
		m.overlayLoading = true
		return m, loadGroupPageCommand(m.client, m.token, m.groupInfo.GroupID, m.groupPage+1)
	case "r":
		page := m.groupPage
		if page < 1 {
			page = 1
		}
		m.groupTransferIndex = 0
		m.overlayLoading = true
		return m, loadGroupPageCommand(m.client, m.token, m.groupInfo.GroupID, page)
	case "enter":
		if m.groupTransferIndex < 0 || m.groupTransferIndex >= len(m.groupMembers) {
			return m, nil
		}
		target := m.groupMembers[m.groupTransferIndex]
		if target.UserID == "" {
			m.overlayErr = "成员信息不完整，无法转让"
			return m, nil
		}
		if target.UserID == m.groupUserID() {
			m.overlayErr = "不能把群主转让给自己"
			return m, nil
		}
		m.groupTransferUserID = target.UserID
		m.groupTransferUserName = target.Name
		if m.groupTransferUserName == "" {
			m.groupTransferUserName = target.UserID
		}
		m.openGroupConfirm(groupConfirmTransferOwner, overlayGroupTransfer)
	}
	return m, nil
}

func (m mainWindowModel) handleGroupBotsKey(key string) (mainWindowModel, tea.Cmd) {
	if m.groupInfo == nil {
		return m, nil
	}
	switch key {
	case "esc":
		m.overlay = overlayGroupInfo
		m.overlayErr = ""
		return m, nil
	case "up":
		if m.groupBotIndex > 0 {
			m.groupBotIndex--
		}
	case "down":
		if m.groupBotIndex < len(m.groupBots)-1 {
			m.groupBotIndex++
		}
	case "r":
		m.overlayLoading = true
		m.overlayErr = ""
		return m, groupBotsCommand(m.client, m.token, m.groupInfo.GroupID)
	case "enter":
		if m.groupBotIndex < 0 || m.groupBotIndex >= len(m.groupBots) {
			return m, nil
		}
		bot := m.groupBots[m.groupBotIndex]
		m.overlay = overlayGroupBotPerms
		m.groupBotPermsBotID = bot.BotID
		m.groupBotPermsIndex = 0
		m.overlayErr = ""
		m.overlayLoading = true
		return m, groupBotPermsCommand(m.client, m.token, m.groupInfo.GroupID, bot.BotID)
	case "d":
		if m.groupBotIndex < 0 || m.groupBotIndex >= len(m.groupBots) {
			return m, nil
		}
		m.openGroupConfirm(groupConfirmRemoveBot, overlayGroupBots)
		return m, nil
	}
	return m, nil
}

func (m mainWindowModel) handleGroupBotPermsKey(key string) (mainWindowModel, tea.Cmd) {
	if m.groupInfo == nil || m.groupBotPermsBotID == "" {
		return m, nil
	}
	items := m.groupBotPermItems()
	switch key {
	case "esc":
		m.overlay = overlayGroupBots
		m.overlayErr = ""
		return m, nil
	case "up":
		if m.groupBotPermsIndex > 0 {
			m.groupBotPermsIndex--
		}
	case "down":
		if m.groupBotPermsIndex < len(items)-1 {
			m.groupBotPermsIndex++
		}
	case "r":
		m.overlayLoading = true
		m.overlayErr = ""
		return m, groupBotPermsCommand(m.client, m.token, m.groupInfo.GroupID, m.groupBotPermsBotID)
	case " ", "enter":
		if m.groupBotPermsIndex < 0 || m.groupBotPermsIndex >= len(items) {
			return m, nil
		}
		perms := m.groupBotPerms
		switch items[m.groupBotPermsIndex].kind {
		case groupBotPermEditInfo:
			perms.AllowEditGroupInfo = !perms.AllowEditGroupInfo
		case groupBotPermGag:
			perms.AllowGagMember = !perms.AllowGagMember
		case groupBotPermRemove:
			perms.AllowRemoveMember = !perms.AllowRemoveMember
		case groupBotPermTags:
			perms.AllowGroupTagManage = !perms.AllowGroupTagManage
		}
		m.groupBotPerms = perms
		m.overlayLoading = true
		m.overlayErr = ""
		return m, groupBotPermsEditCommand(m.client, m.token, m.groupInfo.GroupID, m.groupBotPermsBotID, perms)
	}
	return m, nil
}

// openGroupConfirm switches to the confirmation page for a destructive action.
func (m *mainWindowModel) openGroupConfirm(kind groupConfirmKind, returnTo chatOverlay) {
	m.overlay = overlayGroupConfirm
	m.groupConfirmKind = kind
	m.groupConfirmReturn = returnTo
	m.overlayErr = ""
	m.overlayLoading = false
}

func (m mainWindowModel) handleGroupConfirmKey(key string) (mainWindowModel, tea.Cmd) {
	switch key {
	case "esc":
		m.overlay = m.groupConfirmReturn
		m.groupConfirmKind = groupConfirmNone
		return m, nil
	case "enter":
		kind := m.groupConfirmKind
		m.groupConfirmKind = groupConfirmNone
		switch kind {
		case groupConfirmClearLocal:
			if conv := m.selectedConv(); conv != nil {
				delete(m.messages, conv.ChatID)
				m.invalidateMessageLines()
				m.msgScrollMsg = 0
				m.msgFollow = true
				m.okText = "已清空本会话的本地聊天记录"
				m.errText = ""
			}
			m.overlay = overlayGroupInfo
			return m, nil
		case groupConfirmLeave:
			if m.groupInfo == nil {
				return m, nil
			}
			m.overlayLoading = true
			m.overlayErr = ""
			return m, groupLeaveCommand(m.client, m.token, m.groupInfo.GroupID)
		case groupConfirmDismiss:
			if m.groupInfo == nil {
				return m, nil
			}
			m.overlayLoading = true
			m.overlayErr = ""
			return m, groupDismissCommand(m.client, m.token, m.groupInfo.GroupID)
		case groupConfirmRemoveBot:
			if m.groupInfo == nil || m.groupBotIndex < 0 || m.groupBotIndex >= len(m.groupBots) {
				return m, nil
			}
			bot := m.groupBots[m.groupBotIndex]
			m.overlayLoading = true
			m.overlayErr = ""
			return m, groupRemoveBotCommand(m.client, m.token, m.groupInfo.GroupID, bot.BotID)
		case groupConfirmTransferOwner:
			if m.groupInfo == nil || m.groupTransferUserID == "" {
				return m, nil
			}
			m.overlayLoading = true
			m.overlayErr = ""
			return m, groupTransferOwnerCommand(m.client, m.token, m.groupInfo.GroupID, m.groupTransferUserID)
		}
	}
	return m, nil
}

// ---------------------------------------------------------------------------
// messages

// handleGroupOverlayMessage routes the result messages of the group pages.
func (m mainWindowModel) handleGroupOverlayMessage(msg tea.Msg) (mainWindowModel, tea.Cmd) {
	switch msg := msg.(type) {
	case groupBotsLoadedMsg:
		m.overlayLoading = false
		if msg.err != nil {
			if api.IsSessionExpired(msg.err) {
				return m, func() tea.Msg { return expiringTokenMsg{token: m.token, err: msg.err} }
			}
			m.overlayErr = api.FriendlyMessage(msg.err)
			return m, nil
		}
		m.groupBots = msg.bots
		m.groupBotIndex = 0
		return m, nil

	case groupInstructionsLoadedMsg:
		m.overlayLoading = false
		if msg.err != nil {
			if api.IsSessionExpired(msg.err) {
				return m, func() tea.Msg { return expiringTokenMsg{token: m.token, err: msg.err} }
			}
			m.overlayErr = api.FriendlyMessage(msg.err)
			return m, nil
		}
		m.groupInstructions = msg.instructions
		m.groupInstrIndex = 0
		return m, nil

	case groupBotPermsLoadedMsg:
		m.overlayLoading = false
		if msg.err != nil {
			if api.IsSessionExpired(msg.err) {
				return m, func() tea.Msg { return expiringTokenMsg{token: m.token, err: msg.err} }
			}
			m.overlayErr = api.FriendlyMessage(msg.err)
			return m, nil
		}
		m.groupBotPerms = msg.perms
		return m, nil

	case groupActionDoneMsg:
		m.overlayLoading = false
		if msg.err != nil {
			if api.IsSessionExpired(msg.err) {
				return m, func() tea.Msg { return expiringTokenMsg{token: m.token, err: msg.err} }
			}
			m.overlayErr = api.FriendlyMessage(msg.err)
			return m, nil
		}
		m.overlayErr = ""
		m.okText = groupActionDoneText(msg.action)
		m.errText = ""
		switch msg.action {
		case "leave-group", "dismiss-group":
			return m, m.closeOverlay()
		case "transfer-owner":
			m.overlay = overlayGroupInfo
			m.groupTransferUserID = ""
			m.groupTransferUserName = ""
			return m, m.reloadGroupAfterAction()
		case "remove-bot":
			m.overlay = overlayGroupBots
			if m.groupInfo != nil {
				m.overlayLoading = true
				return m, groupBotsCommand(m.client, m.token, m.groupInfo.GroupID)
			}
			return m, nil
		case "bot-perms":
			m.overlay = overlayGroupBotPerms
			if m.groupInfo != nil && m.groupBotPermsBotID != "" {
				m.overlayLoading = true
				return m, groupBotPermsCommand(m.client, m.token, m.groupInfo.GroupID, m.groupBotPermsBotID)
			}
			return m, nil
		case "msg-types":
			m.overlay = overlayGroupInfo
			return m, m.reloadGroupAfterAction()
		default:
			return m, m.reloadGroupAfterAction()
		}
	}
	return m, nil
}

// reloadGroupAfterAction reloads the group info so toggles show the new state.
func (m mainWindowModel) reloadGroupAfterAction() tea.Cmd {
	if m.groupInfo == nil {
		return nil
	}
	m.overlayLoading = true
	return loadGroupCommand(m.client, m.token, m.groupInfo.GroupID)
}

func groupActionDoneText(action string) string {
	switch action {
	case "group-edit":
		return "群设置已更新"
	case "msg-types":
		return "消息类型限制已保存"
	case "bot-perms":
		return "机器人权限已更新"
	case "remove-bot":
		return "已移除机器人"
	case "leave-group":
		return "已退出群聊"
	case "dismiss-group":
		return "群聊已解散"
	case "transfer-owner":
		return "已转让群主"
	}
	return "操作成功"
}

// ---------------------------------------------------------------------------
// mouse

// handleGroupOverlayMouse handles wheel scrolling and row clicks on group pages.
func (m mainWindowModel) handleGroupOverlayMouse(msg tea.MouseMsg) (mainWindowModel, tea.Cmd) {
	if delta := wheelDelta(msg); delta != 0 {
		switch m.overlay {
		case overlayGroupInfo:
			m.groupInfoMenuIndex = clamp(m.groupInfoMenuIndex+delta, 0, maxInt(0, len(m.groupMenuItems())-1))
		case overlayGroupMembers:
			m.overlayIndex = clamp(m.overlayIndex+delta, 0, maxInt(0, len(m.groupMembers)-1))
		case overlayGroupMsgType:
			m.groupMsgTypeIndex = clamp(m.groupMsgTypeIndex+delta, 0, len(groupMsgTypeOptions))
		case overlayGroupAdvanced:
			m.groupAdvancedIndex = clamp(m.groupAdvancedIndex+delta, 0, maxInt(0, len(m.groupAdvancedItems())-1))
		case overlayGroupTransfer:
			m.groupTransferIndex = clamp(m.groupTransferIndex+delta, 0, maxInt(0, len(m.groupMembers)-1))
		case overlayGroupBots:
			m.groupBotIndex = clamp(m.groupBotIndex+delta, 0, maxInt(0, len(m.groupBots)-1))
		case overlayGroupBotPerms:
			m.groupBotPermsIndex = clamp(m.groupBotPermsIndex+delta, 0, maxInt(0, len(m.groupBotPermItems())-1))
		case overlayGroupInstructions:
			m.groupInstrIndex = clamp(m.groupInstrIndex+delta, 0, maxInt(0, len(m.groupInstructions)-1))
		}
		return m, nil
	}
	if !isLeftClick(msg) {
		return m, nil
	}
	_, y, ok := mouseBodyLocal(msg, m.width, m.height)
	if !ok {
		return m, nil
	}
	bodyH := m.bodyHeight()
	top, offset, visible := m.groupOverlayListLayout(bodyH)
	row := y - top
	if row < 0 || row >= visible {
		return m, nil
	}
	switch m.overlay {
	case overlayGroupInfo:
		m.groupInfoMenuIndex = offset + row
	case overlayGroupMembers:
		m.overlayIndex = offset + row
	case overlayGroupMsgType:
		m.groupMsgTypeIndex = offset + row
	case overlayGroupAdvanced:
		m.groupAdvancedIndex = offset + row
	case overlayGroupTransfer:
		m.groupTransferIndex = offset + row
	case overlayGroupBots:
		m.groupBotIndex = offset + row
	case overlayGroupBotPerms:
		m.groupBotPermsIndex = offset + row
	case overlayGroupInstructions:
		m.groupInstrIndex = offset + row
	}
	return m, nil
}

// groupOverlayListLayout returns the clickable list geometry of a group page.
func (m mainWindowModel) groupOverlayListLayout(bodyH int) (top, offset, visible int) {
	header := func(h, count, index int) (int, int, int) {
		top = h
		visible = maxInt(1, bodyH-2-top)
		offset = clamp(index-visible+1, 0, maxInt(0, count-visible))
		return top, offset, visible
	}
	switch m.overlay {
	case overlayGroupInfo:
		return header(m.groupInfoHeaderLines(), len(m.groupMenuItems()), m.groupInfoMenuIndex)
	case overlayGroupMembers:
		return header(2, len(m.groupMembers), m.overlayIndex)
	case overlayGroupMsgType:
		return header(2, len(groupMsgTypeOptions)+1, m.groupMsgTypeIndex)
	case overlayGroupAdvanced:
		return header(2, len(m.groupAdvancedItems()), m.groupAdvancedIndex)
	case overlayGroupTransfer:
		return header(2, len(m.groupMembers), m.groupTransferIndex)
	case overlayGroupBots:
		return header(2, len(m.groupBots), m.groupBotIndex)
	case overlayGroupBotPerms:
		return header(2, len(m.groupBotPermItems()), m.groupBotPermsIndex)
	case overlayGroupInstructions:
		return header(2, len(m.groupInstructions), m.groupInstrIndex)
	}
	return bodyH, 0, 0
}

// ---------------------------------------------------------------------------
// titles / hints

// groupOverlayTitle returns the overlay header title for group pages.
func (m mainWindowModel) groupOverlayTitle() string {
	switch m.overlay {
	case overlayGroupInfo:
		return "群资料"
	case overlayGroupMembers:
		return "群成员"
	case overlayGroupMsgType:
		return "消息类型限制"
	case overlayGroupAdvanced:
		return "高级管理"
	case overlayGroupTransfer:
		return "转让群主"
	case overlayGroupBots:
		return "机器人列表"
	case overlayGroupBotPerms:
		return "机器人权限管理"
	case overlayGroupInstructions:
		return "机器人指令管理"
	case overlayGroupConfirm:
		return m.groupConfirmTitle()
	}
	return ""
}

func (m mainWindowModel) groupConfirmTitle() string {
	switch m.groupConfirmKind {
	case groupConfirmLeave:
		return "退出群聊"
	case groupConfirmDismiss:
		return "解散群聊"
	case groupConfirmRemoveBot:
		return "移除机器人"
	case groupConfirmClearLocal:
		return "清空聊天记录"
	case groupConfirmTransferOwner:
		return "转让群主"
	}
	return "确认操作"
}

// groupOverlayHints returns the footer hint of the active group page.
func (m mainWindowModel) groupOverlayHints() string {
	switch m.overlay {
	case overlayGroupInfo:
		return "↑↓ 选择菜单 · Enter 执行 · r 刷新 · Esc 返回 · 鼠标右键关闭"
	case overlayGroupMembers:
		return "↑↓ 选择成员 · PgUp/PgDn 翻页 · r 刷新 · Esc 返回群资料 · 鼠标右键关闭"
	case overlayGroupMsgType:
		return "↑↓ 选择 · 空格/Enter 勾选 · a 全选/全不选 · s 保存 · Esc 返回"
	case overlayGroupAdvanced:
		return "↑↓ 选择 · 空格/Enter 切换 · Esc 返回"
	case overlayGroupTransfer:
		return "↑↓ 选择成员 · PgUp/PgDn 翻页 · Enter 确认转让 · r 刷新 · Esc 返回"
	case overlayGroupBots:
		return "↑↓ 选择 · Enter 权限管理 · d 移除机器人 · r 刷新 · Esc 返回"
	case overlayGroupBotPerms:
		return "↑↓ 选择 · 空格/Enter 切换并保存 · r 刷新 · Esc 返回"
	case overlayGroupInstructions:
		return "↑↓ 浏览 · r 刷新 · Esc 返回"
	case overlayGroupConfirm:
		return "Enter 确认 · Esc 取消"
	}
	return "Esc 返回"
}

// groupConfirmPrompt is the question shown on the confirmation page.
func (m mainWindowModel) groupConfirmPrompt() string {
	switch m.groupConfirmKind {
	case groupConfirmLeave:
		return "确定退出该群聊吗？本操作不可撤销。"
	case groupConfirmDismiss:
		return "确定解散该群聊吗？所有成员都会被移出。"
	case groupConfirmRemoveBot:
		return "确定把该机器人移出群聊吗？"
	case groupConfirmClearLocal:
		return "确定清空本会话的本地聊天记录吗？（只影响本机缓存）"
	case groupConfirmTransferOwner:
		return "确定把群主转让给「" + m.groupTransferUserName +
			"」吗？转让后你将成为普通成员，该操作不可撤销。"
	}
	return ""
}

// ---------------------------------------------------------------------------
// rendering

// groupInfoHeaderLines counts the rows above the first-level group menu.
func (m mainWindowModel) groupInfoHeaderLines() int {
	if m.groupInfo == nil {
		return 2 // title + loading hint
	}
	lines := 4 // title, group number/category, owner/headcount/nickname, switches
	if m.groupInfo.Introduction != "" {
		lines++
	}
	return lines
}

// groupMembersHeaderLines counts the rows above the second-level member list.
func (m mainWindowModel) groupMembersHeaderLines() int {
	return 2
}

// groupOverlayBody renders the body of every group page.
func (m mainWindowModel) groupOverlayBody(bodyH, width int) []string {
	var lines []string
	add := func(parts ...string) {
		for _, text := range parts {
			for _, part := range strings.Split(text, "\n") {
				lines = append(lines, padLine(part, width))
			}
		}
	}
	status := ""
	switch {
	case m.overlayLoading:
		status = lipgloss.JoinHorizontal(lipgloss.Center, m.spinner.View(), " ", hintStyle.Render("加载中…"))
	case m.overlayErr != "":
		status = errStyle.Render(truncate(m.overlayErr, width))
	}

	switch m.overlay {
	case overlayGroupInfo:
		m.renderGroupMenu(add, bodyH, width)
	case overlayGroupMembers:
		m.renderGroupMembers(add, bodyH, width)
	case overlayGroupMsgType:
		m.renderGroupMsgType(add, bodyH, width)
	case overlayGroupAdvanced:
		m.renderGroupAdvanced(add, bodyH, width)
	case overlayGroupTransfer:
		m.renderGroupTransfer(add, bodyH, width)
	case overlayGroupBots:
		m.renderGroupBots(add, bodyH, width)
	case overlayGroupBotPerms:
		m.renderGroupBotPerms(add, bodyH, width)
	case overlayGroupInstructions:
		m.renderGroupInstructions(add, bodyH, width)
	case overlayGroupConfirm:
		add(chatTitleStyle.Render(" " + m.groupConfirmTitle()))
		add("")
		add(hintStyle.Render(" " + truncate(m.groupConfirmPrompt(), width-4)))
		add("")
		add(hintStyle.Render(" Enter 确认 · Esc 取消"))
	}
	add(status)

	out := lines
	for len(out) < bodyH {
		out = append(out, padLine("", width))
	}
	if len(out) > bodyH {
		out = out[:bodyH]
	}
	return out
}

func (m mainWindowModel) renderGroupMenu(add func(...string), bodyH, width int) {
	if m.groupInfo == nil {
		add(chatTitleStyle.Render(" 群资料"))
		add(hintStyle.Render(" 正在加载群资料…"))
		return
	}
	info := m.groupInfo
	identity := m.groupIdentityLabel()
	title := " " + truncate(info.Name, maxInt(8, width-12))
	if identity != "" {
		title += "  [" + identity + "]"
	}
	add(chatTitleStyle.Render(truncate(title, width-2)))
	add(hintStyle.Render(" 群号 " + info.GroupID + " · 分类 " + valueOrDash(info.CategoryName)))
	add(hintStyle.Render(fmt.Sprintf(" 群主 %s · 人数 %d · 我的群昵称 %s",
		truncate(valueOrDash(info.Owner), 16), info.Headcount, truncate(valueOrDash(info.MyGroupNickname), 16))))
	add(hintStyle.Render(fmt.Sprintf(" 进群口令 %s · 加入推荐 %s · 免打扰 %s · 置顶 %s",
		truncate(valueOrDash(info.GroupCode), 16), toggleLabel(info.Recommendation),
		toggleLabel(info.DoNotDisturb), toggleLabel(info.Top))))
	if info.Introduction != "" {
		add(hintStyle.Render(" 简介: " + truncate(info.Introduction, width-8)))
	}
	items := m.groupMenuItems()
	_, offset, visible := m.groupOverlayListLayout(bodyH)
	for i := offset; i < len(items) && i < offset+visible; i++ {
		item := items[i]
		marker := "  "
		style := valueStyle
		if i == m.groupInfoMenuIndex {
			marker = lipgloss.NewStyle().Foreground(colorAccent).Render("▌ ")
			style = convSelectedStyle
		}
		label := item.label
		if item.value != "" {
			label = padLine(item.label, maxInt(8, width/2)) + item.value
		}
		add(marker + style.Render(padLine(label, width-4)))
	}
}

func (m mainWindowModel) renderGroupMembers(add func(...string), bodyH, width int) {
	if m.groupInfo == nil {
		add(chatTitleStyle.Render(" 群成员"))
		add(hintStyle.Render(" 正在加载群成员…"))
		return
	}
	add(chatTitleStyle.Render(" 群成员"))
	add(hintStyle.Render(fmt.Sprintf(" %s · 共 %d 人  第 %d 页",
		truncate(m.groupInfo.Name, maxInt(8, width-24)), m.groupTotal, m.groupPage)))
	_, offset, visible := m.groupOverlayListLayout(bodyH)
	for i := offset; i < len(m.groupMembers) && i < offset+visible; i++ {
		member := m.groupMembers[i]
		marker := "  "
		style := valueStyle
		if i == m.overlayIndex {
			marker = lipgloss.NewStyle().Foreground(colorAccent).Render("▌ ")
			style = convSelectedStyle
		}
		label := member.Name
		if label == "" {
			label = member.UserID
		}
		label += "  " + permissionLabel(member.PermissionLevel)
		if member.IsGag {
			label += "（禁言）"
		}
		add(marker + style.Render(padLine(label, width-4)))
	}
	if len(m.groupMembers) == 0 && !m.overlayLoading {
		add(hintStyle.Render(" 暂无成员"))
	}
}

func (m mainWindowModel) renderGroupMsgType(add func(...string), bodyH, width int) {
	add(chatTitleStyle.Render(" 消息类型限制"))
	add(hintStyle.Render(" 请选择允许发送的消息类型"))
	selected := m.groupMsgTypeChecked()
	_, offset, visible := m.groupOverlayListLayout(bodyH)
	row := func(index int, label string, checked bool) {
		marker := "  "
		style := valueStyle
		if index == m.groupMsgTypeIndex {
			marker = lipgloss.NewStyle().Foreground(colorAccent).Render("▌ ")
			style = convSelectedStyle
		}
		box := "[ ]"
		if checked {
			box = "[x]"
		}
		add(marker + style.Render(padLine(box+" "+label, width-4)))
	}
	all := len(selected) == len(groupMsgTypeOptions)
	if offset == 0 {
		row(0, "全部", all)
	}
	for i, option := range groupMsgTypeOptions {
		index := i + 1
		if index < offset || index >= offset+visible {
			continue
		}
		row(index, option.Label, selected[option.ID])
	}
}

func (m mainWindowModel) renderGroupAdvanced(add func(...string), bodyH, width int) {
	add(chatTitleStyle.Render(" 高级管理"))
	add(hintStyle.Render(" 群成员的可见性与云盘权限"))
	items := m.groupAdvancedItems()
	_, offset, visible := m.groupOverlayListLayout(bodyH)
	for i := offset; i < len(items) && i < offset+visible; i++ {
		item := items[i]
		marker := "  "
		style := valueStyle
		if i == m.groupAdvancedIndex {
			marker = lipgloss.NewStyle().Foreground(colorAccent).Render("▌ ")
			style = convSelectedStyle
		}
		label := item.label
		if item.value != "" {
			label = padLine(item.label, maxInt(8, width/2)) + item.value
		}
		add(marker + style.Render(padLine(label, width-4)))
	}
}

// renderGroupTransfer renders the member picker used to transfer ownership.
func (m mainWindowModel) renderGroupTransfer(add func(...string), bodyH, width int) {
	add(chatTitleStyle.Render(" 转让群主"))
	add(hintStyle.Render(" 选择新的群主；转让后你将成为普通成员，该操作不可撤销"))
	_, offset, visible := m.groupOverlayListLayout(bodyH)
	selfID := m.groupUserID()
	for i := offset; i < len(m.groupMembers) && i < offset+visible; i++ {
		member := m.groupMembers[i]
		marker := "  "
		style := valueStyle
		if i == m.groupTransferIndex {
			marker = lipgloss.NewStyle().Foreground(colorAccent).Render("▌ ")
			style = convSelectedStyle
		}
		label := member.Name
		if label == "" {
			label = member.UserID
		}
		label += "  " + permissionLabel(member.PermissionLevel)
		if selfID != "" && member.UserID == selfID {
			label += "（我）"
		}
		add(marker + style.Render(padLine(label, width-4)))
	}
	if len(m.groupMembers) == 0 && !m.overlayLoading {
		add(hintStyle.Render(" 暂无可选成员"))
	}
}

func (m mainWindowModel) renderGroupBots(add func(...string), bodyH, width int) {
	add(chatTitleStyle.Render(" 机器人列表"))
	add(hintStyle.Render(" Enter 权限管理 · d 移除机器人"))
	_, offset, visible := m.groupOverlayListLayout(bodyH)
	for i := offset; i < len(m.groupBots) && i < offset+visible; i++ {
		bot := m.groupBots[i]
		marker := "  "
		style := valueStyle
		if i == m.groupBotIndex {
			marker = lipgloss.NewStyle().Foreground(colorAccent).Render("▌ ")
			style = convSelectedStyle
		}
		add(marker + style.Render(padLine(truncate(bot.Name, width-8), width-4)))
	}
	if len(m.groupBots) == 0 && !m.overlayLoading {
		add(hintStyle.Render(" 本群还没有机器人"))
	}
}

func (m mainWindowModel) renderGroupBotPerms(add func(...string), bodyH, width int) {
	add(chatTitleStyle.Render(" " + truncate(m.groupBotName(), width-4) + " 权限管理"))
	add(hintStyle.Render(" 空格/Enter 切换并立即保存"))
	items := m.groupBotPermItems()
	_, offset, visible := m.groupOverlayListLayout(bodyH)
	for i := offset; i < len(items) && i < offset+visible; i++ {
		item := items[i]
		marker := "  "
		style := valueStyle
		if i == m.groupBotPermsIndex {
			marker = lipgloss.NewStyle().Foreground(colorAccent).Render("▌ ")
			style = convSelectedStyle
		}
		add(marker + style.Render(padLine(padLine(item.label, maxInt(8, width/2))+item.value, width-4)))
	}
	add(hintStyle.Render(" 允许获取群成员列表：接口未公开，暂不支持"))
}

func (m mainWindowModel) renderGroupInstructions(add func(...string), bodyH, width int) {
	add(chatTitleStyle.Render(" 机器人指令管理"))
	add(hintStyle.Render(" 群内机器人指令及其可用范围"))
	_, offset, visible := m.groupOverlayListLayout(bodyH)
	for i := offset; i < len(m.groupInstructions) && i < offset+visible; i++ {
		instruction := m.groupInstructions[i]
		marker := "  "
		style := valueStyle
		if i == m.groupInstrIndex {
			marker = lipgloss.NewStyle().Foreground(colorAccent).Render("▌ ")
			style = convSelectedStyle
		}
		label := instruction.Name
		if instruction.BotName != "" {
			label += "  " + instruction.BotName
		}
		label += "  " + instructionAuthLabel(instruction.Auth)
		add(marker + style.Render(padLine(truncate(label, width-4), width-4)))
	}
	if len(m.groupInstructions) == 0 && !m.overlayLoading {
		add(hintStyle.Render(" 本群还没有机器人指令"))
	}
}

// instructionAuthLabel maps auth (0/1/2/3) of group instructions.
func instructionAuthLabel(auth int32) string {
	switch auth {
	case 0:
		return "所有人可用"
	case 1:
		return "所有人禁用"
	case 2:
		return "群主可用"
	case 3:
		return "群主管理员可用"
	}
	return "未知"
}

func valueOrDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}
