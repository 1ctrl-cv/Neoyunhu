package tui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"neoyunhu/internal/api"
	"neoyunhu/internal/logging"
)

// timeNow and timeLocation are variables so tests can freeze time and use a
// deterministic timezone for snapshot tests.
var (
	timeNow      = time.Now
	timeLocation = time.Local
)

// chatFocus identifies the focused pane of the main window.
type chatFocus int

const (
	focusSidebar chatFocus = iota
	focusSearch
	focusConversations
	focusMessages
	focusInput
)

// Sidebar entries of the main window (the chat page is current).
const sidebarChat = 0

// Message send state used to restore the input on failure.
const (
	// sidebarWidth fits the two-character sidebar labels ("会话" etc.) plus one
	// cell of padding on each side.
	sidebarWidth = 6
	panelGap     = 3 // " │ "
)

// mainWindowModel is the post-login chat window: sidebar + conversation list +
// chat panel with message history and input box.
type mainWindowModel struct {
	client *api.Client
	token  string
	user   *api.UserInfo

	width, height int

	conversations      []api.Conversation
	conversationsTotal int
	filtered           []api.Conversation
	selected           int
	convOffset         int
	sidebarCursor      section

	search textinput.Model
	input  textinput.Model

	focus chatFocus

	messages      map[string][]api.Message
	msgOffset     int
	msgFollow     bool
	msgHasMore    map[string]bool
	loadingOlder  bool
	pendingText   string
	pendingChatID string
	pendingMsgID  string

	// One-entry render cache for the message history (large-list performance).
	// Rendered message cache shared by all model copies (Bubble Tea passes the
	// model by value, so a plain slice field would only update a copy).
	renderCache *messageRenderCache
	msgVersion  int

	// Inline image messages: the chosen protocol (text / sixel), loaded
	// images keyed by URL, and per-URL loading/failed state.
	imageProtocol    string
	chatImages       map[string]image.Image
	chatImageLoading map[string]bool
	chatImageFailed  map[string]bool

	// Message operations (selection, quote, overlays, drafts).
	overlay               chatOverlay
	overlayInput          textinput.Model
	overlayIndex          int
	overlayLoading        bool
	overlayErr            string
	selectedMsg           int
	msgScrollChat         string
	msgScrollMsg          int
	quoteMsg              *api.Message
	forwardTargets        []api.Conversation
	searchResults         []api.SearchResult
	groupInfo             *api.GroupInfo
	groupMembers          []api.GroupMember
	groupTotal            int
	groupPage             int
	groupInfoMenuIndex    int
	groupMsgTypes         []int32
	groupMsgTypeIndex     int
	groupAdvancedIndex    int
	groupTransferIndex    int
	groupTransferUserID   string
	groupTransferUserName string
	groupBots             []api.GroupBot
	groupBotIndex         int
	groupBotPermsBotID    string
	groupBotPerms         api.GroupBotPermissions
	groupBotPermsIndex    int
	groupInstructions     []api.GroupInstruction
	groupInstrIndex       int
	groupConfirmKind      groupConfirmKind
	groupConfirmReturn    chatOverlay
	userProfile           *api.UserProfile
	drafts                map[string]string
	draftChatID           string
	lastDraftChat         string
	lastDraftSent         string
	draftSeq              uint64
	lastDraftSentAt       time.Time
	lastInputAt           time.Time
	lastAppliedDraft      string
	lastAppliedDraftSet   bool

	ws              *api.WSClient
	wsConnected     bool
	wsEverConnected bool

	loadingConversations bool
	loadingMessages      bool
	sending              bool
	errText              string
	okText               string
	spinner              spinner.Model
}

// messageRenderCache holds the last rendered message lines for the selected
// conversation. It is shared through a pointer so View (which receives a copy
// of the model) can keep it warm across frames.
type messageRenderCache struct {
	lines    []string
	starts   []int
	version  int
	chatID   string
	width    int
	selected int
}

// newMainWindowModel creates the chat window for a logged in account.
func newMainWindowModel(client *api.Client, token string, user *api.UserInfo) mainWindowModel {
	search := newTextInput("search chats", false, 64)
	message := newTextInput("type a message, Enter to send", false, 2000)
	m := mainWindowModel{
		client:       client,
		token:        token,
		user:         user,
		search:       search,
		input:        message,
		overlayInput: newOverlayInput(""),
		focus:        focusConversations,
		messages:     map[string][]api.Message{},
		msgHasMore:   map[string]bool{},
		drafts:       map[string]string{},
		spinner:      newSpinner(),
		msgFollow:    true,
		renderCache:  &messageRenderCache{},

		chatImages:       map[string]image.Image{},
		chatImageLoading: map[string]bool{},
		chatImageFailed:  map[string]bool{},
	}
	return m
}

// withUser updates the account profile (used when login could not fetch it).
func (m mainWindowModel) withUser(user *api.UserInfo) mainWindowModel {
	if user != nil {
		m.user = user
	}
	return m
}

// resize records the terminal size and keeps textinput widths in sync so long
// values scroll horizontally instead of wrapping the rendered layout.
func (m mainWindowModel) resize(width, height int) mainWindowModel {
	m.width, m.height = width, height
	inner := m.innerWidth()
	m.search.Width = maxInt(4, m.convPanelWidth(inner)-5)
	m.input.Width = maxInt(4, m.chatWidth()-5)
	m.overlayInput.Width = maxInt(4, inner-10)
	return m
}

// init starts loading the conversation list.
func (m mainWindowModel) init() (mainWindowModel, tea.Cmd) {
	m.loadingConversations = true
	m.errText = ""
	m.okText = ""
	return m, tea.Batch(m.spinner.Tick, loadConversationsCmd(m.client, m.token))
}

// ---------------------------------------------------------------------------
// commands

// loadConversationsCmd fetches the conversation list.
func loadConversationsCmd(client *api.Client, token string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		conversations, total, err := client.ConversationsWithTotal(ctx, token)
		return conversationsLoadedMsg{conversations: conversations, total: total, err: err}
	}
}

// loadMessagesCmd fetches the message history of one conversation.
func loadMessagesCmd(client *api.Client, token string, conv api.Conversation) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		messages, err := client.Messages(ctx, token, conv.ChatID, conv.ChatType, 30, "")
		return messagesLoadedMsg{chatID: conv.ChatID, chatType: conv.ChatType, messages: messages, err: err}
	}
}

// chatHistoryPageSize is the number of messages fetched per history page.
const chatHistoryPageSize = 30

// loadOlderMessagesCmd fetches history before the given message id.
func loadOlderMessagesCmd(client *api.Client, token string, conv api.Conversation, beforeMsgID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		messages, err := client.Messages(ctx, token, conv.ChatID, conv.ChatType, chatHistoryPageSize, beforeMsgID)
		return olderMessagesLoadedMsg{chatID: conv.ChatID, messages: messages, err: err}
	}
}

// recallMessagesCmd recalls messages sent by the current account.
func recallMessagesCmd(client *api.Client, token, chatID string, chatType api.ChatType, msgIDs []string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return messageRecalledMsg{chatID: chatID, msgIDs: msgIDs, err: client.RecallMessages(ctx, token, chatID, chatType, msgIDs...)}
	}
}

// dismissNotificationCmd marks a conversation as read on the server.
func dismissNotificationCmd(client *api.Client, token, chatID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		return notificationsDismissedMsg{chatID: chatID, err: client.DismissNotification(ctx, token, chatID)}
	}
}

// waitWSEventCmd waits for the next realtime event. A closed channel yields a
// wsEventMsg with closed=true so the App stops waiting.
func waitWSEventCmd(ws *api.WSClient) tea.Cmd {
	if ws == nil {
		return nil
	}
	return func() tea.Msg {
		event, ok := <-ws.Events()
		if !ok {
			return wsEventMsg{ws: ws, closed: true}
		}
		return wsEventMsg{ws: ws, event: event}
	}
}

// sendTextCmd sends a text message.
func sendTextCmd(client *api.Client, token string, conv api.Conversation, text string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		msgID, err := client.SendTextMessage(ctx, token, conv.ChatID, conv.ChatType, text)
		return messageSentMsg{chatID: conv.ChatID, msgID: msgID, text: text, err: err}
	}
}

// fetchChatUserCmd loads the account profile for the chat window.
func fetchChatUserCmd(client *api.Client, token string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		user, err := client.UserInfo(ctx, token)
		return chatUserMsg{user: user, err: err}
	}
}

// ---------------------------------------------------------------------------
// update

// Update handles messages for the main window.
func (m mainWindowModel) Update(msg tea.Msg) (mainWindowModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		if !m.isBusy() {
			return m, nil
		}
		return m, cmd

	case conversationsLoadedMsg:
		m.loadingConversations = false
		if msg.err != nil {
			return m, m.handleErr(msg.err, "加载会话列表失败")
		}
		m.conversations = msg.conversations
		m.conversationsTotal = msg.total
		m.applyFilter()
		m.errText = ""
		if cmd := m.ensureMessagesCmd(); cmd != nil {
			return m, cmd
		}
		return m, nil

	case messagesLoadedMsg:
		m.loadingMessages = false
		if msg.err != nil {
			return m, m.handleErr(msg.err, "加载消息失败")
		} // The response may arrive after the user switched conversations. Only
		// the cached history is updated unconditionally; view state (selection,
		// follow mode, offsets) is reset only for the still-selected chat.
		merged := mergeLoadedMessages(msg.messages, m.messages[msg.chatID])
		m.messages[msg.chatID] = merged
		m.invalidateMessageLines()
		// A reload is a good opportunity to retry images that failed earlier.
		m.chatImageFailed = map[string]bool{}
		m.msgHasMore[msg.chatID] = len(msg.messages) >= chatHistoryPageSize
		if conv := m.selectedConv(); conv != nil && conv.ChatID == msg.chatID {
			m.errText = ""
			m.msgFollow = true
			m.msgOffset = 0
			m.selectedMsg = len(merged) - 1
			m.draftChatID = msg.chatID
			if draft, ok := m.drafts[msg.chatID]; ok && strings.TrimSpace(m.input.Value()) == "" {
				m.input.SetValue(draft)
			}
		}
		// Opening a conversation marks it as read.
		return m, tea.Batch(m.markConversationRead(msg.chatID), m.prefetchChatImagesCmd())

	case olderMessagesLoadedMsg:
		m.loadingOlder = false
		if msg.err != nil {
			return m, m.handleErr(msg.err, "加载更早消息失败")
		}
		existing := m.messages[msg.chatID]
		seen := make(map[string]bool, len(existing))
		for _, message := range existing {
			seen[message.MsgID] = true
		}
		older := make([]api.Message, 0, len(msg.messages))
		for _, message := range msg.messages {
			if message.MsgID != "" && seen[message.MsgID] {
				continue
			}
			older = append(older, message)
		}
		m.msgHasMore[msg.chatID] = len(msg.messages) >= chatHistoryPageSize
		if len(older) == 0 {
			m.msgHasMore[msg.chatID] = false
			return m, nil
		}
		isCurrent := m.selectedConv() != nil && m.selectedConv().ChatID == msg.chatID
		oldLines := 0
		if isCurrent {
			oldLines = len(m.messageLines())
		}
		m.messages[msg.chatID] = append(older, existing...)
		m.invalidateMessageLines()
		m.trimHistory(msg.chatID)
		if !isCurrent {
			return m, nil
		}
		if m.selectedMsg >= 0 {
			m.selectedMsg += len(older)
		}
		newLines := len(m.messageLines())
		m.msgFollow = false
		if delta := newLines - oldLines; delta > 0 {
			m.msgOffset += delta
		}
		m.errText = ""
		return m, m.prefetchChatImagesCmd()

	case messageRecalledMsg:
		if msg.err != nil {
			m.errText = api.FriendlyMessage(msg.err)
			return m, nil
		}
		ids := make(map[string]bool, len(msg.msgIDs))
		for _, id := range msg.msgIDs {
			ids[id] = true
		}
		history := m.messages[msg.chatID]
		for i := range history {
			if ids[history[i].MsgID] {
				history[i].Recalled = true
				history[i].Content = api.MessageContent{}
			}
		}
		m.invalidateMessageLines()
		m.okText = "消息已撤回"
		m.errText = ""
		return m, nil

	case notificationsDismissedMsg:
		if msg.err != nil && !api.IsSessionExpired(msg.err) {
			// Not fatal: the badge is already cleared locally.
			m.errText = api.FriendlyMessage(msg.err)
		}
		return m, nil

	case messageSentMsg:
		m.sending = false
		m.removePendingMessage(m.pendingChatID, m.pendingMsgID)
		m.pendingChatID = ""
		m.pendingMsgID = ""
		if msg.err != nil {
			m.errText = api.FriendlyMessage(msg.err)
			if m.pendingText != "" {
				if conv := m.selectedConv(); conv != nil && conv.ChatID == msg.chatID {
					m.input.SetValue(m.pendingText)
				} else if m.drafts != nil {
					// The user switched conversations while sending; keep the
					// text with its own conversation instead of overwriting
					// whatever is typed in the newly selected one.
					m.drafts[msg.chatID] = m.pendingText
				}
			}
			m.pendingText = ""
			return m, nil
		}
		m.appendOwnMessage(msg.chatID, msg.msgID, msg.text)
		m.okText = "消息已发送"
		m.errText = ""
		m.pendingText = ""
		return m, nil

	case chatUserMsg:
		if msg.user != nil {
			m.user = msg.user
		}
		if msg.err != nil {
			m.errText = "加载账号信息失败: " + api.FriendlyMessage(msg.err)
		}
		return m, nil

	case forwardDoneMsg, searchDoneMsg, groupInfoLoadedMsg, userProfileLoadedMsg, imageSentMsg:
		return m.handleOverlayMessage(msg)

	case groupBotsLoadedMsg, groupBotPermsLoadedMsg, groupInstructionsLoadedMsg, groupActionDoneMsg:
		return m.handleGroupOverlayMessage(msg)

	case imageViewDoneMsg:
		logging.Info("图片查看器: 消息已到达聊天模型 (err=%v)", msg.err)
		if msg.err != nil {
			m.errText = "打开图片失败: " + api.FriendlyMessage(msg.err)
		}
		return m, tea.ClearScreen

	case chatImageLoadedMsg:
		if msg.url == "" {
			return m, nil
		}
		delete(m.chatImageLoading, msg.url)
		if msg.err != nil || msg.img == nil {
			if m.chatImageFailed == nil {
				m.chatImageFailed = map[string]bool{}
			}
			m.chatImageFailed[msg.url] = true
			m.invalidateMessageLines()
			return m, nil
		}
		if m.chatImages == nil {
			m.chatImages = map[string]image.Image{}
		}
		m.chatImages[msg.url] = msg.img
		delete(m.chatImageFailed, msg.url)
		if len(m.chatImages) > 64 {
			for url := range m.chatImages {
				if url != msg.url {
					delete(m.chatImages, url)
					break
				}
			}
		}
		m.invalidateMessageLines()
		return m, nil

	case mediaCachedMsg:
		if msg.err != nil {
			m.errText = api.FriendlyMessage(msg.err)
			return m, nil
		}
		m.okText = "已缓存到 " + msg.path
		m.errText = ""
		return m, nil

	case tea.MouseMsg:
		if m.overlay != overlayNone {
			return m.handleOverlayMouse(msg)
		}
		return m.handleMouse(msg)

	case tea.KeyMsg:
		if m.overlay != overlayNone {
			return m.handleOverlayKey(msg)
		}
		return m.handleKey(msg)

	default:
		if m.overlay == overlaySearch || m.overlay == overlayImageSend {
			var cmd tea.Cmd
			m.overlayInput, cmd = m.overlayInput.Update(msg)
			return m, cmd
		}
		// Cursor blink / paste for the focused text input.
		var cmd tea.Cmd
		switch m.focus {
		case focusSearch:
			m.search, cmd = m.search.Update(msg)
			return m, cmd
		case focusInput:
			m.input, cmd = m.input.Update(msg)
			return m, cmd
		}
		return m, nil
	}
}

// handleErr shows an error; session expiry is forwarded to the App.
func (m mainWindowModel) handleErr(err error, prefix string) tea.Cmd {
	if api.IsSessionExpired(err) {
		return func() tea.Msg { return expiringTokenMsg{token: m.token, err: err} }
	}
	m.errText = prefix + ": " + api.FriendlyMessage(err)
	return nil
}

// handleKey processes key presses.
func (m mainWindowModel) handleKey(msg tea.KeyMsg) (mainWindowModel, tea.Cmd) {
	key := msg.String()

	// Global navigation.
	switch key {
	case "tab":
		m.setFocus(m.nextFocus(1))
		return m, m.applyFocus()
	case "shift+tab":
		m.setFocus(m.nextFocus(-1))
		return m, m.applyFocus()
	}

	switch m.focus {
	case focusSidebar:
		return m.handleSidebarKey(key, msg)
	case focusSearch:
		return m.handleSearchKey(key, msg)
	case focusConversations:
		return m.handleConversationsKey(key)
	case focusMessages:
		return m.handleMessagesKey(key)
	default:
		return m.handleInputKey(key, msg)
	}
}

// handleSidebarKey handles navigation inside the sidebar.
func (m mainWindowModel) handleSidebarKey(key string, msg tea.KeyMsg) (mainWindowModel, tea.Cmd) {
	switch key {
	case "up":
		m.sidebarCursor = nextSectionCursor(m.sidebarCursor, -1)
		return m, nil
	case "down":
		m.sidebarCursor = nextSectionCursor(m.sidebarCursor, 1)
		return m, nil
	case "enter":
		if m.sidebarCursor == sectionChat {
			m.setFocus(focusConversations)
			return m, m.applyFocus()
		}
		target := m.sidebarCursor
		return m, func() tea.Msg { return switchSectionMsg{to: target} }
	case "r":
		return m.refreshConversations()
	case "right":
		m.setFocus(focusConversations)
		return m, m.applyFocus()
	}
	return m, nil
}

// handleSearchKey handles typing in the search box.
func (m mainWindowModel) handleSearchKey(key string, msg tea.KeyMsg) (mainWindowModel, tea.Cmd) {
	switch key {
	case "esc":
		m.search.SetValue("")
		m.applyFilter()
		m.setFocus(focusConversations)
		return m, m.applyFocus()
	case "enter", "down":
		m.setFocus(focusConversations)
		return m, m.applyFocus()
	case "up":
		m.setFocus(focusSidebar)
		return m, m.applyFocus()
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	m.applyFilter()
	return m, cmd
}

// handleConversationsKey handles navigation in the conversation list.
func (m mainWindowModel) handleConversationsKey(key string) (mainWindowModel, tea.Cmd) {
	switch key {
	case "up":
		return m, m.moveSelectionWithDraft(-1)
	case "down":
		return m, m.moveSelectionWithDraft(1)
	case "pgup":
		return m, m.moveSelectionWithDraft(-m.conversationPageSize())
	case "pgdown":
		return m, m.moveSelectionWithDraft(m.conversationPageSize())
	case "home", "g":
		delta := -m.selected
		return m, m.moveSelectionWithDraft(delta)
	case "end", "G":
		delta := len(m.filtered) - 1 - m.selected
		return m, m.moveSelectionWithDraft(delta)
	case "enter":
		if conv := m.selectedConv(); conv != nil {
			m.setFocus(focusInput)
			return m, m.applyFocus()
		}
		return m, nil
	case "/":
		m.setFocus(focusSearch)
		return m, m.applyFocus()
	case "r":
		return m.refreshConversations()
	case "esc", "left":
		m.setFocus(focusSidebar)
		return m, m.applyFocus()
	}
	return m, nil
}

// handleMessagesKey handles scrolling in the message history.
func (m mainWindowModel) handleMessagesKey(key string) (mainWindowModel, tea.Cmd) {
	switch key {
	case "up":
		if m.selectedMsg <= 0 {
			return m.loadOlderMessages()
		}
		m.moveMsgSelection(-1)
		if m.selectedMsg <= 3 {
			if loadCmd := m.autoLoadOlderCmd(); loadCmd != nil {
				return m, loadCmd
			}
		}
	case "down":
		m.moveMsgSelection(1)
	case "pgup":
		if m.scrollSelectedMessage(-maxInt(1, m.messageViewportHeight()-1)) {
			return m, nil
		}
		if m.selectedMsg <= 0 {
			return m.loadOlderMessages()
		}
		m.moveMsgSelection(-6)
		if m.selectedMsg <= 3 {
			if loadCmd := m.autoLoadOlderCmd(); loadCmd != nil {
				return m, loadCmd
			}
		}
	case "pgdown":
		if m.scrollSelectedMessage(maxInt(1, m.messageViewportHeight()-1)) {
			return m, nil
		}
		m.moveMsgSelection(6)
	case "home", "g":
		m.selectedMsg = 0
		m.ensureSelectedVisible()
		if loadCmd := m.autoLoadOlderCmd(); loadCmd != nil {
			return m, loadCmd
		}
	case "end", "G":
		if conv := m.selectedConv(); conv != nil {
			m.selectedMsg = maxInt(0, len(m.messages[conv.ChatID])-1)
		}
		m.msgFollow = true
	case "enter":
		m.setFocus(focusInput)
		return m, m.applyFocus()
	case "v":
		if message := m.selectedMessage(); message != nil {
			if postID := articlePostID(*message); postID > 0 {
				return m, func() tea.Msg { return openArticleMsg{postID: postID} }
			}
		}
		m.errText = "请选择一条文章消息"
		return m, nil
	case "q":
		return m.quoteSelectedMessage()
	case "f":
		return m.openForwardOverlay()
	case "s":
		return m.openSearchOverlay()
	case "i":
		return m.openInfoOverlay()
	case "p", "ctrl+o":
		return m.openImageOverlay()
	case "o":
		if message := m.selectedMessage(); message != nil {
			return m, cacheMediaCommand(*message)
		}
	case "b":
		return m.openImageViewer()
	case "x":
		return m.recallSelectedMessage()
	case "esc", "left":
		m.setFocus(focusConversations)
		return m, m.applyFocus()
	case "r":
		if conv := m.selectedConv(); conv != nil {
			m.loadingMessages = true
			return m, tea.Batch(m.spinner.Tick, loadMessagesCmd(m.client, m.token, *conv))
		}
	}
	return m, nil
}

// openImageViewer opens the selected image message in the full-screen viewer.
func (m mainWindowModel) openImageViewer() (mainWindowModel, tea.Cmd) {
	message := m.selectedMessage()
	if message == nil || message.ContentType != 2 {
		m.errText = "请选择一条图片消息"
		return m, nil
	}
	img, loaded := m.chatImageLoaded(chatImageURL(*message))
	if !loaded {
		m.errText = "图片还在加载，请稍候再按 b"
		return m, nil
	}
	if img == nil {
		m.errText = "图片加载失败，按 r 重新加载会话后可重试"
		return m, nil
	}
	return m, viewImageCommand(img, m.imageProtocol, m.width, m.height)
}

// quoteSelectedMessage starts a quoted reply to the highlighted message.
func (m mainWindowModel) quoteSelectedMessage() (mainWindowModel, tea.Cmd) {
	message := m.selectedMessage()
	if message == nil || message.Recalled || message.Pending {
		m.errText = "请选择一条可引用的消息"
		return m, nil
	}
	quoted := *message
	m.quoteMsg = &quoted
	m.setFocus(focusInput)
	m.errText = ""
	m.okText = "已引用消息，输入回复后发送"
	return m, m.applyFocus()
}

// recallSelectedMessage recalls the highlighted own message.
func (m mainWindowModel) recallSelectedMessage() (mainWindowModel, tea.Cmd) {
	message := m.selectedMessage()
	conv := m.selectedConv()
	if message != nil && conv != nil && message.IsOwn() && !message.Recalled && !message.Pending {
		return m, recallMessagesCmd(m.client, m.token, conv.ChatID, conv.ChatType, []string{message.MsgID})
	}
	return m.recallLastOwnMessage()
}

// recallLastOwnMessage recalls the newest own, non-recalled message.
func (m mainWindowModel) recallLastOwnMessage() (mainWindowModel, tea.Cmd) {
	conv := m.selectedConv()
	if conv == nil {
		return m, nil
	}
	history := m.messages[conv.ChatID]
	for i := len(history) - 1; i >= 0; i-- {
		message := history[i]
		if message.Recalled || !message.IsOwn() {
			continue
		}
		return m, recallMessagesCmd(m.client, m.token, conv.ChatID, conv.ChatType, []string{message.MsgID})
	}
	m.errText = "没有可撤回的自己的消息"
	return m, nil
}

// handleInputKey handles the message input box.
func (m mainWindowModel) handleInputKey(key string, msg tea.KeyMsg) (mainWindowModel, tea.Cmd) {
	switch key {
	case "enter":
		return m.sendCurrent()
	case "ctrl+o":
		return m.openImageOverlay()
	case "esc":
		if m.quoteMsg != nil {
			m.quoteMsg = nil
			m.okText = "已取消引用"
			return m, nil
		}
		m.setFocus(focusMessages)
		return m, m.applyFocus()
	case "up":
		m.setFocus(focusMessages)
		m.moveMsgSelection(-1)
		return m, m.applyFocus()
	}
	var cmd tea.Cmd
	before := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.lastInputAt = timeNow()
	}
	if draftCmd := m.maybeSyncDraft(); draftCmd != nil {
		cmd = tea.Batch(cmd, draftCmd)
	}
	return m, cmd
}

// ---------------------------------------------------------------------------
// focus & selection helpers

// setFocus sets the focused pane and blurs the text inputs.
func (m *mainWindowModel) setFocus(focus chatFocus) {
	m.focus = focus
	m.search.Blur()
	m.input.Blur()
}

// applyFocus focuses the active text input and returns its blink command.
func (m *mainWindowModel) applyFocus() tea.Cmd {
	switch m.focus {
	case focusSearch:
		return m.search.Focus()
	case focusInput:
		return m.input.Focus()
	}
	return nil
}

// nextFocus cycles focus panes.
func (m mainWindowModel) nextFocus(delta int) chatFocus {
	order := []chatFocus{focusSidebar, focusSearch, focusConversations, focusMessages, focusInput}
	index := 0
	for i, focus := range order {
		if focus == m.focus {
			index = i
			break
		}
	}
	n := len(order)
	index = ((index+delta)%n + n) % n
	return order[index]
}

// selectedConv returns the selected conversation (or nil).
func (m mainWindowModel) selectedConv() *api.Conversation {
	if len(m.filtered) == 0 {
		return nil
	}
	index := clamp(m.selected, 0, len(m.filtered)-1)
	return &m.filtered[index]
}

// applyFilter recomputes the filtered list from the search box.
func (m *mainWindowModel) applyFilter() {
	query := strings.ToLower(strings.TrimSpace(m.search.Value()))
	if query == "" {
		m.filtered = append([]api.Conversation(nil), m.conversations...)
	} else {
		filtered := make([]api.Conversation, 0, len(m.conversations))
		for _, conv := range m.conversations {
			if strings.Contains(strings.ToLower(conv.DisplayName()), query) ||
				strings.Contains(strings.ToLower(conv.Preview()), query) {
				filtered = append(filtered, conv)
			}
		}
		m.filtered = filtered
	}
	if m.selected >= len(m.filtered) {
		m.selected = maxInt(0, len(m.filtered)-1)
	}
	m.ensureVisibleSelection()
}

// moveSelection moves the conversation selection and keeps it visible.
func (m *mainWindowModel) moveSelection(delta int) {
	if len(m.filtered) == 0 {
		m.selected = 0
		return
	}
	m.selected = clamp(m.selected+delta, 0, len(m.filtered)-1)
	m.ensureVisibleSelection()
}

// ensureVisibleSelection adjusts the list scroll offset so the selection shows.
func (m *mainWindowModel) ensureVisibleSelection() {
	visible := m.conversationPageSize()
	if visible <= 0 {
		return
	}
	if m.selected < m.convOffset {
		m.convOffset = m.selected
	}
	if m.selected >= m.convOffset+visible {
		m.convOffset = m.selected - visible + 1
	}
	if m.convOffset < 0 {
		m.convOffset = 0
	}
	if m.convOffset > m.selected {
		m.convOffset = m.selected
	}
}

// ensureMessagesCmd loads messages for the selected conversation when they were
// never fetched during this session.
func (m *mainWindowModel) ensureMessagesCmd() tea.Cmd {
	conv := m.selectedConv()
	if conv == nil {
		return nil
	}
	if _, ok := m.messages[conv.ChatID]; ok {
		return m.markConversationRead(conv.ChatID)
	}
	m.loadingMessages = true
	return tea.Batch(m.spinner.Tick, loadMessagesCmd(m.client, m.token, *conv))
}

// refreshConversations reloads the conversation list.
func (m mainWindowModel) refreshConversations() (mainWindowModel, tea.Cmd) {
	m.loadingConversations = true
	m.errText = ""
	m.okText = ""
	m.messages = map[string][]api.Message{}
	return m, tea.Batch(m.spinner.Tick, loadConversationsCmd(m.client, m.token))
}

// sendCurrent sends the text in the input box.
func (m mainWindowModel) sendCurrent() (mainWindowModel, tea.Cmd) {
	text := strings.TrimSpace(m.input.Value())
	if text == "" || m.sending {
		return m, nil
	}
	conv := m.selectedConv()
	if conv == nil {
		m.errText = "请先选择一个会话"
		return m, nil
	}
	content := api.MessageContent{Text: text, MentionedIDs: extractMentions(text)}
	quoteID := ""
	if m.quoteMsg != nil {
		quoteID = m.quoteMsg.MsgID
		content.QuoteMsgText = m.quoteMsg.Preview()
	}
	m.sending = true
	m.pendingText = text
	m.input.SetValue("")
	m.quoteMsg = nil
	m.errText = ""
	m.okText = ""
	nowMs := uint64(timeNow().UnixMilli())
	pendingID := fmt.Sprintf("local-%d", timeNow().UnixNano())
	pending := api.Message{
		MsgID:       pendingID,
		Direction:   "right",
		ContentType: api.ContentTypeText,
		Content:     content,
		TimestampMs: nowMs,
		Pending:     true,
	}
	if m.user != nil && m.user.Data != nil {
		pending.Sender.ID = m.user.Data.ID
		pending.Sender.Name = m.ownDisplayName(conv.ChatID)
	}
	m.messages[conv.ChatID] = append(m.messages[conv.ChatID], pending)
	m.trimHistory(conv.ChatID)
	m.selectedMsg = len(m.messages[conv.ChatID]) - 1
	m.pendingChatID = conv.ChatID
	m.pendingMsgID = pendingID
	m.msgFollow = true
	m.invalidateMessageLines()
	return m, tea.Batch(m.spinner.Tick,
		sendMessageOptionsCmd(m.client, m.token, *conv, content, api.ContentTypeText, quoteID),
		m.clearDraftCmd(conv.ChatID))
}

// clearDraftCmd deletes the local draft and clears it on the server.
func (m *mainWindowModel) clearDraftCmd(chatID string) tea.Cmd {
	if chatID == "" {
		return nil
	}
	delete(m.drafts, chatID)
	m.lastDraftChat = chatID
	m.lastDraftSent = ""
	m.lastDraftSentAt = timeNow()
	if m.ws == nil {
		return nil
	}
	seq := m.nextDraftSeq()
	ws := m.ws
	return func() tea.Msg {
		_ = ws.SendInputInfoSeq(chatID, "", "", seq)
		return nil
	}
}

// ownDisplayName returns the name to display for a locally created own
// message. History messages carry the server-provided display name, which in
// groups is the member's group nickname; fall back to the account name only
// before any own message exists (or without a profile).
func (m mainWindowModel) ownDisplayName(chatID string) string {
	history := m.messages[chatID]
	for i := len(history) - 1; i >= 0; i-- {
		message := history[i]
		if message.IsOwn() && !message.Pending && message.Sender.Name != "" {
			return message.Sender.Name
		}
	}
	if m.user != nil && m.user.Data != nil && m.user.Data.Name != "" {
		return m.user.Data.Name
	}
	return "我"
}

// appendOwnMessage appends a locally sent message and updates the conversation
// preview. It never moves the cursor away from a different conversation the
// user switched to while the send was in flight.
func (m *mainWindowModel) appendOwnMessage(chatID, msgID, text string) {
	nowMs := uint64(timeNow().UnixMilli())
	own := api.Message{
		MsgID:       msgID,
		Direction:   "right",
		ContentType: api.ContentTypeText,
		Content:     api.MessageContent{Text: text},
		TimestampMs: nowMs,
	}
	if m.user != nil && m.user.Data != nil {
		own.Sender.ID = m.user.Data.ID
		own.Sender.Name = m.ownDisplayName(chatID)
	}
	active := m.selectedConv() != nil && m.selectedConv().ChatID == chatID
	selectedBefore := ""
	if conv := m.selectedConv(); conv != nil {
		selectedBefore = conv.ChatID
	}
	m.messages[chatID] = append(m.messages[chatID], own)
	m.trimHistory(chatID)
	m.invalidateMessageLines()
	if active {
		m.msgFollow = true
	}

	for i := range m.conversations {
		if m.conversations[i].ChatID != chatID {
			continue
		}
		conv := m.conversations[i]
		conv.ChatContent = text
		conv.SendTimestamp = nowMs / 1000
		conv.Unread = 0
		conv.At = false
		m.conversations = append(m.conversations[:i], m.conversations[i+1:]...)
		m.conversations = append([]api.Conversation{conv}, m.conversations...)
		break
	}
	m.applyFilter()
	if !active {
		if selectedBefore != "" {
			for i, conv := range m.filtered {
				if conv.ChatID == selectedBefore {
					m.selected = i
					break
				}
			}
		}
		m.ensureVisibleSelection()
		return
	}
	for i, conv := range m.filtered {
		if conv.ChatID == chatID {
			m.selected = i
			break
		}
	}
	m.ensureVisibleSelection()
}

// openConversation selects a conversation by chat id (creating a local entry
// when it does not exist yet), loads its history and focuses the input box.
func (m mainWindowModel) openConversation(chatID string, chatType api.ChatType, name, avatarURL string) (mainWindowModel, tea.Cmd) {
	if chatID == "" {
		return m, nil
	}
	m.search.SetValue("")
	m.saveConversationDraft()
	m.applyFilter()
	index := -1
	for i := range m.filtered {
		if m.filtered[i].ChatID == chatID {
			index = i
			break
		}
	}
	if index < 0 {
		now := timeNow()
		conv := api.Conversation{
			ChatID:        chatID,
			ChatType:      chatType,
			Name:          name,
			AvatarURL:     avatarURL,
			TimestampMs:   uint64(now.UnixMilli()),
			SendTimestamp: uint64(now.Unix()),
		}
		m.conversations = append([]api.Conversation{conv}, m.conversations...)
		m.applyFilter()
		for i := range m.filtered {
			if m.filtered[i].ChatID == chatID {
				index = i
				break
			}
		}
	}
	if index >= 0 {
		m.selected = index
		m.ensureVisibleSelection()
	}
	if conv := m.selectedConv(); conv != nil {
		m.restoreConversationDraft(conv.ChatID)
	}
	m.setFocus(focusInput)
	m.errText = ""
	var cmds []tea.Cmd
	if cmd := m.ensureMessagesCmd(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	cmds = append(cmds, m.applyFocus())
	return m, tea.Batch(cmds...)
}

// markConversationRead clears the local unread badge and asks the server to
// dismiss the notification for that conversation.
func (m *mainWindowModel) markConversationRead(chatID string) tea.Cmd {
	for i := range m.conversations {
		if m.conversations[i].ChatID != chatID {
			continue
		}
		if m.conversations[i].Unread == 0 && !m.conversations[i].At {
			return nil
		}
		m.conversations[i].Unread = 0
		m.conversations[i].At = false
		m.applyFilter()
		return dismissNotificationCmd(m.client, m.token, chatID)
	}
	return nil
}

// loadOlderMessages fetches the previous page of history for the active chat.
func (m mainWindowModel) loadOlderMessages() (mainWindowModel, tea.Cmd) {
	conv := m.selectedConv()
	if conv == nil || m.loadingOlder {
		return m, nil
	}
	if has, ok := m.msgHasMore[conv.ChatID]; ok && !has {
		return m, nil
	}
	messages := m.messages[conv.ChatID]
	if len(messages) == 0 || messages[0].MsgID == "" {
		return m, nil
	}
	m.loadingOlder = true
	return m, tea.Batch(m.spinner.Tick, loadOlderMessagesCmd(m.client, m.token, *conv, messages[0].MsgID))
}

// autoLoadOlderCmd prefetches the previous history page when the viewport is
// close to the top, so scrolling up keeps loading older messages automatically.
func (m *mainWindowModel) autoLoadOlderCmd() tea.Cmd {
	if m.loadingOlder {
		return nil
	}
	conv := m.selectedConv()
	if conv == nil {
		return nil
	}
	if has, ok := m.msgHasMore[conv.ChatID]; ok && !has {
		return nil
	}
	messages := m.messages[conv.ChatID]
	if len(messages) == 0 || messages[0].MsgID == "" {
		return nil
	}
	m.loadingOlder = true
	return tea.Batch(m.spinner.Tick, loadOlderMessagesCmd(m.client, m.token, *conv, messages[0].MsgID))
}

// ---------------------------------------------------------------------------
// realtime events

// handleWSEvent applies one realtime WebSocket event to the chat window.
func (m mainWindowModel) handleWSEvent(event api.WSEvent) (mainWindowModel, tea.Cmd) {
	switch event.Kind {
	case api.WSEventConnected:
		m.wsConnected = true
		m.errText = ""
		if !m.wsEverConnected {
			m.wsEverConnected = true
			return m, nil
		}
		// Reconnected after a drop: resync the list and the open history.
		var resync []tea.Cmd
		if len(m.conversations) > 0 {
			m.loadingConversations = true
			resync = append(resync, m.spinner.Tick, loadConversationsCmd(m.client, m.token))
		}
		if conv := m.selectedConv(); conv != nil {
			m.loadingMessages = true
			resync = append(resync, m.spinner.Tick, loadMessagesCmd(m.client, m.token, *conv))
		}
		return m, tea.Batch(resync...)
	case api.WSEventDisconnected:
		m.wsConnected = false
		if event.Err != nil && !errors.Is(event.Err, api.ErrWSClosed) {
			m.errText = "实时连接中断: " + api.FriendlyMessage(event.Err)
		}
		return m, nil
	case api.WSEventPush:
		if event.Push != nil {
			return m.applyPush(*event.Push)
		}
	case api.WSEventEdit:
		if event.Push != nil {
			return m.applyEdit(*event.Push)
		}
	case api.WSEventRecall:
		if event.Recall != nil {
			return m.applyRecall(*event.Recall)
		}
	case api.WSEventStream:
		if event.Stream != nil {
			return m.applyStream(event.Stream)
		}
	case api.WSEventInviteApply:
		m.okText = "收到新的好友/群邀请"
	case api.WSEventDraft:
		if draft, err := api.DecodeDraftInput(event.Raw); err == nil {
			m.applyRemoteDraft(draft)
		}
	}
	return m, nil
}

// applyRemoteDraft merges a draft pushed from another device. The official
// client applies the incoming draft to the open composer (the server treats
// drafts as overwrite, not merge) unless the user typed within the last
// moment; drafts for other conversations are kept for later.
func (m *mainWindowModel) applyRemoteDraft(draft *api.DraftInput) {
	if draft == nil || draft.ChatID == "" {
		return
	}
	// The server may broadcast our own inputInfo back to us (or an older
	// keystroke after a newer one). Like the official client, ignore draft
	// pushes for one second after we sent one, otherwise the cursor jumps while
	// typing.
	if !m.lastDraftSentAt.IsZero() && timeNow().Sub(m.lastDraftSentAt) < time.Second {
		return
	}
	if draft.ChatID == m.draftChatID {
		// Same duplicate push as the one already applied: ignore it.
		if m.lastAppliedDraftSet && draft.Input == m.lastAppliedDraft {
			return
		}
		// Don't overwrite text the user is actively typing; keep it for the
		// next conversation switch instead.
		if !m.lastInputAt.IsZero() && timeNow().Sub(m.lastInputAt) < 100*time.Millisecond {
			if m.drafts == nil {
				m.drafts = map[string]string{}
			}
			m.drafts[draft.ChatID] = draft.Input
			return
		}
		if m.input.Value() != draft.Input {
			m.input.SetValue(draft.Input)
			m.lastInputAt = timeNow()
			m.lastAppliedDraft = draft.Input
			m.lastAppliedDraftSet = true
		}
		return
	}
	if m.drafts == nil {
		m.drafts = map[string]string{}
	}
	m.drafts[draft.ChatID] = draft.Input
}

// messageFromPush converts a PushMessage into a Message.
func (m mainWindowModel) messageFromPush(p api.PushMessage) api.Message {
	direction := "left"
	if m.user != nil && m.user.Data != nil && p.Sender.ID != "" && p.Sender.ID == m.user.Data.ID {
		direction = "right"
	}
	return api.Message{
		MsgID:       p.MsgID,
		Sender:      p.Sender,
		Direction:   direction,
		ContentType: p.ContentType,
		Content:     p.Content,
		TimestampMs: p.TimestampMs,
		MsgSeq:      p.MsgSeq,
		QuoteMsgID:  p.QuoteMsgID,
		Edited:      p.EditTimestamp > 0,
	}
}

// applyPush appends/replaces a pushed message and updates the conversation list.
func (m *mainWindowModel) applyPush(p api.PushMessage) (mainWindowModel, tea.Cmd) {
	if p.ChatID == "" {
		return *m, nil
	}
	message := m.messageFromPush(p)
	own := message.IsOwn()

	// Update the cached history when it was already loaded.
	if history, loaded := m.messages[p.ChatID]; loaded {
		replaced := false
		for i := range history {
			if history[i].MsgID == message.MsgID {
				history[i] = message
				replaced = true
				break
			}
		}
		if !replaced {
			m.messages[p.ChatID] = append(history, message)
			m.trimHistory(p.ChatID)
		}
		m.invalidateMessageLines()
	}

	active := m.selectedConv() != nil && m.selectedConv().ChatID == p.ChatID
	selectedBefore := ""
	if m.selectedConv() != nil {
		selectedBefore = m.selectedConv().ChatID
	}
	index := m.conversationIndex(p.ChatID)
	var cmds []tea.Cmd
	if index < 0 {
		// A message from a conversation we do not know yet: reload the list.
		cmds = append(cmds, loadConversationsCmd(m.client, m.token))
		return *m, tea.Batch(cmds...)
	}
	conv := m.conversations[index]
	previousUnread := conv.Unread
	conv.ChatContent = message.Preview()
	conv.SendTimestamp = p.TimestampMs / 1000
	if own || active {
		conv.Unread = 0
		conv.At = false
	} else {
		conv.Unread++
	}
	// Move the conversation to the top of the list.
	m.conversations = append(m.conversations[:index], m.conversations[index+1:]...)
	m.conversations = append([]api.Conversation{conv}, m.conversations...)
	m.applyFilter()
	if active {
		for i := range m.filtered {
			if m.filtered[i].ChatID == p.ChatID {
				m.selected = i
				break
			}
		}
		if previousUnread > 0 && !own {
			cmds = append(cmds, dismissNotificationCmd(m.client, m.token, p.ChatID))
		}
	} else if selectedBefore != "" {
		// Keep the cursor on the previously selected conversation.
		for i := range m.filtered {
			if m.filtered[i].ChatID == selectedBefore {
				m.selected = i
				break
			}
		}
	}
	m.ensureVisibleSelection()
	return *m, tea.Batch(cmds...)
}

// applyEdit updates an edited message in the cache.
func (m *mainWindowModel) applyEdit(p api.PushMessage) (mainWindowModel, tea.Cmd) {
	for chatID, history := range m.messages {
		for i := range history {
			if history[i].MsgID != p.MsgID {
				continue
			}
			history[i].Content = p.Content
			history[i].ContentType = p.ContentType
			history[i].Edited = true
			m.invalidateMessageLines()
			if chatID == p.ChatID {
				m.updateConversationPreview(chatID, history[i].Preview())
			}
			return *m, nil
		}
	}
	return *m, nil
}

// applyRecall marks messages as recalled.
func (m *mainWindowModel) applyRecall(recall api.RecallMessage) (mainWindowModel, tea.Cmd) {
	if recall.ChatID == "" {
		return *m, nil
	}
	ids := make(map[string]bool, len(recall.MsgIDs))
	for _, id := range recall.MsgIDs {
		ids[id] = true
	}
	history := m.messages[recall.ChatID]
	anyRecalled := false
	for i := range history {
		match := ids[history[i].MsgID]
		if !match && len(ids) == 0 && recall.MsgSeq > 0 {
			match = history[i].MsgSeq == recall.MsgSeq
		}
		if !match {
			continue
		}
		history[i].Recalled = true
		history[i].Content = api.MessageContent{}
		anyRecalled = true
		m.invalidateMessageLines()
	}
	if anyRecalled && len(history) > 0 && ids[history[len(history)-1].MsgID] {
		m.updateConversationPreview(recall.ChatID, "撤回了一条消息")
	}
	return *m, nil
}

// applyStream appends streamed text to an existing message.
func (m *mainWindowModel) applyStream(stream *api.StreamMessage) (mainWindowModel, tea.Cmd) {
	history := m.messages[stream.ChatID]
	for i := range history {
		if history[i].MsgID != stream.MsgID {
			continue
		}
		history[i].Content.Text += stream.Content
		m.invalidateMessageLines()
		if i == len(history)-1 {
			m.updateConversationPreview(stream.ChatID, history[i].Preview())
		}
		return *m, nil
	}
	return *m, nil
}

// updateConversationPreview updates the latest-message preview of a conversation.
func (m *mainWindowModel) updateConversationPreview(chatID, preview string) {
	for i := range m.conversations {
		if m.conversations[i].ChatID == chatID {
			m.conversations[i].ChatContent = preview
			m.applyFilter()
			return
		}
	}
}

// conversationIndex returns the index of a conversation in the full list.
func (m mainWindowModel) conversationIndex(chatID string) int {
	for i := range m.conversations {
		if m.conversations[i].ChatID == chatID {
			return i
		}
	}
	return -1
}

// isBusy reports whether any visible loading indicator is active. The spinner
// only reschedules itself while something is loading, so an idle TUI no longer
// redraws at 10Hz.
func (m mainWindowModel) isBusy() bool {
	return m.loadingConversations || m.loadingMessages || m.loadingOlder ||
		m.sending || m.overlayLoading
}

// conversationPageSize returns how many conversations fit on screen.
func (m mainWindowModel) conversationPageSize() int {
	height := m.conversationViewportHeight()
	return maxInt(1, height/2)
}

// sendMessageOptionsCmd sends text with quote/@ options.
func sendMessageOptionsCmd(client *api.Client, token string, conv api.Conversation, content api.MessageContent, contentType int32, quoteID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
		defer cancel()
		msgID, err := client.SendMessageWithOptions(ctx, token, conv.ChatID, conv.ChatType, content, contentType, quoteID)
		return messageSentMsg{chatID: conv.ChatID, msgID: msgID, text: content.Text, err: err}
	}
}

// extractMentions parses "@123456" tokens into mentioned user IDs.
func extractMentions(text string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, field := range strings.Fields(text) {
		if !strings.HasPrefix(field, "@") || len(field) < 2 {
			continue
		}
		id := strings.TrimRight(field[1:], ",.，。:：;；!！?？")
		if id == "" || seen[id] {
			continue
		}
		digitOnly := true
		for _, r := range id {
			if r < '0' || r > '9' {
				digitOnly = false
				break
			}
		}
		if !digitOnly {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

// draftFlushCmd pushes the current input as a WebSocket draft.
func (m *mainWindowModel) draftFlushCmd() tea.Cmd {
	if m.ws == nil || m.draftChatID == "" {
		return nil
	}
	seq := m.nextDraftSeq()
	ws := m.ws
	chatID := m.draftChatID
	input := m.input.Value()
	m.lastDraftChat = chatID
	m.lastDraftSent = input
	m.lastDraftSentAt = timeNow()
	return func() tea.Msg {
		_ = ws.SendInputInfoSeq(chatID, input, "", seq)
		return nil
	}
}

// nextDraftSeq returns a monotonically increasing draft sequence number so the
// WebSocket layer can discard stale writes that were scheduled out of order.
func (m *mainWindowModel) nextDraftSeq() uint64 {
	m.draftSeq++
	return m.draftSeq
}

// maybeSyncDraft pushes every input change over the realtime connection, so
// other devices see the draft immediately instead of waiting for a throttle
// window to expire (the old 900ms throttle could leave the last keystrokes
// unsent indefinitely when the user stopped typing).
func (m *mainWindowModel) maybeSyncDraft() tea.Cmd {
	if m.ws == nil || m.draftChatID == "" {
		return nil
	}
	input := m.input.Value()
	if m.lastDraftChat == m.draftChatID && m.lastDraftSent == input {
		return nil
	}
	m.lastDraftChat = m.draftChatID
	m.lastDraftSent = input
	m.lastDraftSentAt = timeNow()
	seq := m.nextDraftSeq()
	ws := m.ws
	chatID := m.draftChatID
	return func() tea.Msg {
		_ = ws.SendInputInfoSeq(chatID, input, "", seq)
		return nil
	}
}

// moveSelectionWithDraft flushes the current draft and loads the new chat.
func (m *mainWindowModel) moveSelectionWithDraft(delta int) tea.Cmd {
	flush := m.draftFlushCmd()
	m.saveConversationDraft()
	m.moveSelection(delta)
	if conv := m.selectedConv(); conv != nil {
		m.restoreConversationDraft(conv.ChatID)
	}
	return tea.Batch(flush, m.ensureMessagesCmd())
}

// saveConversationDraft keeps the current input with its conversation and
// clears per-conversation transient state before switching to another one.
func (m *mainWindowModel) saveConversationDraft() {
	if m.draftChatID != "" {
		if m.drafts == nil {
			m.drafts = map[string]string{}
		}
		if text := m.input.Value(); strings.TrimSpace(text) != "" {
			m.drafts[m.draftChatID] = text
		} else {
			delete(m.drafts, m.draftChatID)
		}
	}
	m.quoteMsg = nil
	m.input.SetValue("")
	m.draftChatID = ""
}

// restoreConversationDraft loads the stored draft for the newly selected chat.
func (m *mainWindowModel) restoreConversationDraft(chatID string) {
	m.draftChatID = chatID
	m.lastInputAt = timeNow()
	m.lastDraftSentAt = time.Time{}
	m.lastAppliedDraft = ""
	m.lastAppliedDraftSet = false
	if m.drafts == nil {
		m.drafts = map[string]string{}
	}
	if draft, ok := m.drafts[chatID]; ok {
		m.input.SetValue(draft)
	} else {
		m.input.SetValue("")
	}
}

// moveMsgSelection moves the highlighted message and keeps it visible.
func (m *mainWindowModel) moveMsgSelection(delta int) {
	conv := m.selectedConv()
	if conv == nil {
		return
	}
	history := m.messages[conv.ChatID]
	if len(history) == 0 {
		m.selectedMsg = -1
		return
	}
	if m.selectedMsg < 0 || m.selectedMsg >= len(history) {
		m.selectedMsg = len(history) - 1
	}
	m.selectedMsg = clamp(m.selectedMsg+delta, 0, len(history)-1)
	m.ensureSelectedVisible()
}

// ensureSelectedVisible scrolls the viewport to the selected message. When the
// selected message is taller than the viewport it stays scrollable instead of
// being clipped to its last screenful.
func (m *mainWindowModel) ensureSelectedVisible() {
	conv := m.selectedConv()
	if conv == nil || m.selectedMsg < 0 {
		return
	}
	lines := m.messageLines()
	if m.renderCache == nil || m.selectedMsg >= len(m.renderCache.starts) {
		return
	}
	starts := m.renderCache.starts
	start := starts[m.selectedMsg]
	end := len(lines)
	if m.selectedMsg+1 < len(starts) {
		end = starts[m.selectedMsg+1]
	}
	height := m.messageViewportHeight()
	maxOffset := maxInt(0, len(lines)-height)
	targetChanged := m.msgScrollChat != conv.ChatID || m.msgScrollMsg != m.selectedMsg
	m.msgScrollChat = conv.ChatID
	m.msgScrollMsg = m.selectedMsg

	if end-start > height {
		lo := start
		hi := end - height
		offset := m.msgOffset
		if targetChanged {
			// Start reading a newly selected long message from its beginning.
			offset = lo
		} else {
			offset = clamp(offset, lo, hi)
		}
		m.msgOffset = clamp(offset, 0, maxOffset)
		m.msgFollow = false
		return
	}

	offset := m.msgOffset
	if m.msgFollow {
		offset = maxOffset
	}
	if start < offset {
		offset = start
	}
	if end > offset+height {
		offset = end - height
	}
	offset = clamp(offset, 0, maxOffset)
	m.msgOffset = offset
	m.msgFollow = offset >= maxOffset
}

// scrollSelectedMessage scrolls inside a selected message that is taller than
// the viewport. It reports whether the view actually moved; at the message
// boundaries callers fall back to normal selection movement.
func (m *mainWindowModel) scrollSelectedMessage(delta int) bool {
	conv := m.selectedConv()
	if conv == nil || m.selectedMsg < 0 {
		return false
	}
	lines := m.messageLines()
	if m.renderCache == nil || m.selectedMsg >= len(m.renderCache.starts) {
		return false
	}
	starts := m.renderCache.starts
	start := starts[m.selectedMsg]
	end := len(lines)
	if m.selectedMsg+1 < len(starts) {
		end = starts[m.selectedMsg+1]
	}
	height := m.messageViewportHeight()
	if end-start <= height {
		return false
	}
	lo := start
	hi := end - height
	current := m.msgOffset
	if m.msgFollow {
		current = maxInt(0, len(lines)-height)
	}
	current = clamp(current, lo, hi)
	next := clamp(current+delta, lo, hi)
	if next == current {
		return false
	}
	m.msgOffset = next
	m.msgFollow = false
	m.msgScrollChat = conv.ChatID
	m.msgScrollMsg = m.selectedMsg
	return true
}

// handleMouse handles click and wheel events in the chat window.
func (m mainWindowModel) handleMouse(msg tea.MouseMsg) (mainWindowModel, tea.Cmd) {
	x, y, ok := mouseBodyLocal(msg, m.width, m.height)
	if !ok || m.width == 0 {
		return m, nil
	}
	inner := m.innerWidth()
	convW := m.convPanelWidth(inner)
	listStart := sidebarWidth + panelGap
	chatStart := listStart + convW + panelGap

	if delta := wheelDelta(msg); delta != 0 {
		switch {
		case x < listStart:
			return m, nil
		case x < chatStart:
			return m, m.moveSelectionWithDraft(delta)
		default:
			// Wheels move the selected message like ↑/↓; a message taller
			// than the viewport scrolls internally first.
			if m.scrollSelectedMessage(delta * 3) {
				return m, nil
			}
			if delta < 0 {
				if m.selectedMsg <= 0 {
					return m.loadOlderMessages()
				}
				m.moveMsgSelection(-1)
				if m.selectedMsg <= 3 {
					if loadCmd := m.autoLoadOlderCmd(); loadCmd != nil {
						return m, loadCmd
					}
				}
			} else {
				m.moveMsgSelection(1)
			}
			return m, nil
		}
	}
	if !isLeftClick(msg) {
		return m, nil
	}

	// Sidebar.
	if x < sidebarWidth {
		if sec, hit := sectionAtRow(y); hit {
			m.sidebarCursor = sec
			if sec == sectionChat {
				m.setFocus(focusConversations)
				return m, m.applyFocus()
			}
			return m, func() tea.Msg { return switchSectionMsg{to: sec} }
		}
		return m, nil
	}
	if x < listStart {
		return m, nil
	}

	// Conversation column: search box (2 lines) then two-line rows.
	if x < chatStart {
		if y <= 1 {
			m.setFocus(focusSearch)
			return m, m.applyFocus()
		}
		row := y - 2
		index := m.convOffset + row/2
		if row >= 0 && row < m.conversationViewportHeight() && index >= 0 && index < len(m.filtered) {
			m.saveConversationDraft()
			m.selected = index
			m.ensureVisibleSelection()
			if conv := m.selectedConv(); conv != nil {
				m.restoreConversationDraft(conv.ChatID)
			}
			m.setFocus(focusConversations)
			return m, m.ensureMessagesCmd()
		}
		return m, nil
	}

	// Chat column: header, rule, message viewport, input box.
	viewportTop := 2
	inputTop := viewportTop + m.messageViewportHeight()
	if y >= inputTop {
		m.setFocus(focusInput)
		return m, m.applyFocus()
	}
	if y >= viewportTop {
		m.setFocus(focusMessages)
		lines := m.messageLines()
		height := m.messageViewportHeight()
		maxOffset := maxInt(0, len(lines)-height)
		offset := m.msgOffset
		if m.msgFollow {
			offset = maxOffset
		}
		clickedLine := y - viewportTop + offset
		index := 0
		var starts []int
		if m.renderCache != nil {
			starts = m.renderCache.starts
		}
		for i, start := range starts {
			if start <= clickedLine {
				index = i
			} else {
				break
			}
		}
		if len(starts) > 0 {
			m.selectedMsg = index
			m.ensureSelectedVisible()
			if message := m.selectedMessage(); message != nil {
				if postID := articlePostID(*message); postID > 0 {
					return m, func() tea.Msg { return openArticleMsg{postID: postID} }
				}
			}
		}
		return m, m.applyFocus()
	}
	return m, nil
}

// ---------------------------------------------------------------------------
// layout helpers

// innerWidth is the usable body width (inside the full-screen padding).
func (m mainWindowModel) innerWidth() int {
	width, _ := screenSize(m.width, m.height)
	return width - 2*chromePadX
}

// bodyHeight is the number of body rows used by the chat frame.
func (m mainWindowModel) bodyHeight() int {
	_, height := screenSize(m.width, m.height)
	return maxInt(8, height-4)
}

// conversationViewportHeight returns the number of lines of the list area.
func (m mainWindowModel) conversationViewportHeight() int {
	// search (1) + separator (1) + status (1)
	return maxInt(2, m.bodyHeight()-3)
}

// messageViewportHeight returns the number of visible message lines.
func (m mainWindowModel) messageViewportHeight() int {
	// header (1) + separator (1) + input (2); a quote preview adds one row.
	return maxInt(3, m.bodyHeight()-4-m.quoteExtra())
}

// quoteExtra returns the extra rows used by the active quote preview.
func (m mainWindowModel) quoteExtra() int {
	if m.quoteMsg != nil {
		return 1
	}
	return 0
}

// convPanelWidth returns the conversation panel width.
func (m mainWindowModel) convPanelWidth(inner int) int {
	width := clamp(inner/3, 20, 36)
	chatWidth := inner - sidebarWidth - 2*panelGap - width
	if chatWidth < 28 {
		width = maxInt(16, inner-sidebarWidth-2*panelGap-28)
	}
	return width
}

// ---------------------------------------------------------------------------
// view

// View implements tea.Model for the main window.
func (m mainWindowModel) View() string {
	width, height := screenSize(m.width, m.height)
	inner := width - 2*chromePadX
	bodyH := maxInt(8, height-4)

	if m.overlay != overlayNone {
		return m.overlayView()
	}
	body := m.bodyLines(inner, bodyH)
	// The dot in the top-right corner doubles as the realtime connection
	// indicator: green when connected, yellow while reconnecting. A nil client
	// means realtime is not available, so it must not look connected.
	connected := m.ws != nil && m.wsConnected
	name := "已登录"
	if m.user != nil && m.user.Data != nil && m.user.Data.Name != "" {
		name = truncate(m.user.Data.Name, 24)
	}
	headerRight := wsDotStyle(connected).Render("●") + " " + okStyle.Render(name)
	return screenChromeTop(width, height,
		titleAccentStyle.Render("▌ Neoyunhu"),
		headerRight,
		body,
		m.viewHints(),
	)
}

// bodyLines composes the three columns of the chat window.
func (m mainWindowModel) bodyLines(inner, bodyH int) []string {
	convW := m.convPanelWidth(inner)
	chatW := inner - sidebarWidth - 2*panelGap - convW
	if chatW < 10 {
		chatW = 10
	}

	sidebar := m.sidebarLines(bodyH)
	conversation := m.conversationLines(bodyH, convW)
	chat := m.chatLines(bodyH, chatW)
	divider := dividerStyle.Render("│")

	lines := make([]string, 0, bodyH)
	for i := 0; i < bodyH; i++ {
		chatCell := chat[i]
		if chatCell == imageReserveMarker {
			// Row covered by an inline sixel image: leave it untouched.
			lines = append(lines, imageReserveMarker)
			continue
		}
		left := padLine(sidebar[i], sidebarWidth) + " " + divider + " " +
			padLine(conversation[i], convW) + " " + divider + " "
		if strings.Contains(chatCell, "\x1bP") {
			// Sixel image line: draw the image after the left columns, without
			// padding the chat cells (padding would be printed over the image).
			lines = append(lines, left+chatCell)
			continue
		}
		lines = append(lines, left+padLine(chatCell, chatW))
	}
	return lines
}

// sidebarLines renders the narrow sidebar column.
func (m mainWindowModel) sidebarLines(bodyH int) []string {
	return renderSidebar(bodyH, sectionChat, m.sidebarCursor, m.focus == focusSidebar)
}

// conversationLines renders the search box, conversation list and status line.
func (m mainWindowModel) conversationLines(bodyH, width int) []string {
	lines := make([]string, 0, bodyH)

	// Search box.
	search := m.search
	search.Width = maxInt(4, width-5)
	searchStyle := inputStyle
	if m.focus == focusSearch {
		searchStyle = inputFocusedStyle
	}
	// The underline style renders two lines (text + rule), which doubles as the
	// separator under the search box.
	lines = append(lines, strings.Split(searchStyle.Width(width).Render(search.View()), "\n")...)

	// List area: each conversation occupies two lines.
	listH := maxInt(2, bodyH-3)
	listLines := make([]string, 0, listH)
	if len(m.filtered) == 0 {
		empty := "暂无会话，按 r 刷新"
		if m.search.Value() != "" {
			empty = "没有匹配的会话"
		}
		listLines = append(listLines, hintStyle.Render(truncate(empty, width)))
	} else {
		start := clamp(m.convOffset, 0, len(m.filtered)-1)
		for i := start; i < len(m.filtered) && len(listLines) < listH; i++ {
			for _, row := range m.conversationRow(m.filtered[i], i == m.selected, width) {
				if len(listLines) >= listH {
					break
				}
				listLines = append(listLines, padLine(row, width))
			}
		}
	}
	for len(listLines) < listH {
		listLines = append(listLines, "")
	}
	lines = append(lines, listLines...)

	// Status line.
	lines = append(lines, m.conversationStatus(width))
	return lines
}

// conversationRow renders one conversation as two lines (name + preview).
func (m mainWindowModel) conversationRow(conv api.Conversation, selected bool, width int) []string {
	timeStr := formatConversationTime(conv)
	marker := " "
	if selected {
		marker = lipgloss.NewStyle().Foreground(colorAccent).Render("▌")
	}
	nameWidth := width - 2 - displayWidth(timeStr)
	name := padLine(truncate(conv.DisplayName(), nameWidth), nameWidth)
	var nameRendered string
	if selected {
		nameRendered = convSelectedStyle.Render(name)
	} else {
		nameRendered = convNameStyle.Render(name)
	}
	nameLine := marker + " " + nameRendered + convTimeStyle.Render(timeStr)

	preview := conv.Preview()
	if preview == "" {
		preview = "[消息]"
	}
	badge := ""
	badgeWidth := 0
	if conv.At {
		badge = mentionBadgeStyle.Render("@")
		badgeWidth = displayWidth(badge) + 1
	}
	if conv.Unread > 0 {
		unread := unreadBadgeStyle.Render(fmt.Sprintf("[%d]", conv.Unread))
		if badge != "" {
			badge += " "
		}
		badge += unread
		badgeWidth = displayWidth(badge) + 1
	}
	previewWidth := maxInt(4, width-2-badgeWidth)
	previewLine := "  " + convPreviewStyle.Render(truncate(preview, previewWidth))
	if badge != "" {
		gap := width - displayWidth(previewLine) - displayWidth(badge)
		if gap < 1 {
			gap = 1
		}
		previewLine += strings.Repeat(" ", gap) + badge
	}
	return []string{nameLine, previewLine}
}

// conversationStatus renders the bottom status line of the conversation panel.
func (m mainWindowModel) conversationStatus(width int) string {
	switch {
	case m.loadingConversations:
		return truncate(lipgloss.JoinHorizontal(lipgloss.Center,
			m.spinner.View(), " ", hintStyle.Render("加载会话…")), width)
	case m.errText != "":
		return errStyle.Render(truncate(m.errText, width))
	case m.okText != "":
		return okStyle.Render(truncate(m.okText, width))
	case len(m.conversations) > 0:
		label := fmt.Sprintf("共 %d 个会话", len(m.conversations))
		if m.conversationsTotal > len(m.conversations) {
			label = fmt.Sprintf("已加载 %d / 共 %d 个会话", len(m.conversations), m.conversationsTotal)
		}
		return hintStyle.Render(truncate(label, width))
	}
	return ""
}

// chatLines renders the chat header, message history and input box.
func (m mainWindowModel) chatLines(bodyH, width int) []string {
	conv := m.selectedConv()
	lines := make([]string, 0, bodyH)

	// Header.
	var right []string
	if conv == nil {
		lines = append(lines, composeLeftRight(width,
			chatTitleStyle.Render("选择会话开始聊天"),
			strings.Join(right, "  ")))
	} else {
		title := chatTitleStyle.Render(truncate(conv.DisplayName(), maxInt(8, width/2)))
		subtitle := chatSubtitleStyle.Render(conv.ChatType.Label())
		left := title + "  " + subtitle
		switch {
		case m.loadingMessages:
			right = append(right, lipgloss.JoinHorizontal(lipgloss.Center, m.spinner.View(), " ", hintStyle.Render("加载消息…")))
		case m.loadingOlder:
			right = append(right, lipgloss.JoinHorizontal(lipgloss.Center, m.spinner.View(), " ", hintStyle.Render("加载更早消息…")))
		case conv.Unread > 0:
			right = append(right, unreadBadgeStyle.Render(fmt.Sprintf("未读 %d", conv.Unread)))
		}
		lines = append(lines, composeLeftRight(width, left, strings.Join(right, "  ")))
	}
	lines = append(lines, separator(width))

	// Message viewport.
	height := maxInt(3, bodyH-4-m.quoteExtra())
	viewport := m.messageViewport(height, width)
	lines = append(lines, viewport...)
	if m.quoteMsg != nil {
		quote := " 引用回复: " + truncate(m.quoteMsg.Preview(), maxInt(8, width-12)) + "  （Esc 取消引用）"
		lines = append(lines, hintStyle.Render(truncate(quote, width)))
	}

	// Input box: the underline style renders two lines (text + rule).
	input := m.input
	input.Width = maxInt(4, width-5)
	inputStyleToUse := inputStyle
	if m.focus == focusInput {
		inputStyleToUse = inputFocusedStyle
	}
	lines = append(lines, strings.Split(inputStyleToUse.Width(width).Render(input.View()), "\n")...)
	return lines
}

// messageViewport renders the visible slice of the message history.
func (m mainWindowModel) messageViewport(height, width int) []string {
	conv := m.selectedConv()
	if conv == nil {
		return centerBlock(height, width, []string{
			hintStyle.Render("从左侧选择一个会话"),
			hintStyle.Render("Enter 打开，Tab 切换焦点"),
		})
	}
	all := m.messageLines()
	if len(all) == 0 {
		return centerBlock(height, width, []string{hintStyle.Render("还没有消息，发一句打个招呼吧")})
	}
	maxOffset := maxInt(0, len(all)-height)
	offset := m.msgOffset
	if m.msgFollow {
		offset = maxOffset
	}
	offset = clamp(offset, 0, maxOffset)
	visible := make([]string, 0, height)
	for i := 0; i < height; i++ {
		index := offset + i
		if index < len(all) {
			visible = append(visible, all[index])
		} else {
			visible = append(visible, "")
		}
	}
	return visible
}

// messageLines renders the whole message history for the selected chat.
func (m *mainWindowModel) messageLines() []string {
	conv := m.selectedConv()
	if conv == nil {
		return nil
	}
	if m.renderCache == nil {
		m.renderCache = &messageRenderCache{}
	}
	cache := m.renderCache
	width := m.chatWidth()
	if cache.lines != nil && cache.version == m.msgVersion &&
		cache.chatID == conv.ChatID && cache.width == width &&
		cache.selected == m.selectedMsg {
		return cache.lines
	}
	lines, starts := m.buildMessageLines(conv, width)
	cache.lines = lines
	cache.starts = starts
	cache.version = m.msgVersion
	cache.chatID = conv.ChatID
	cache.width = width
	cache.selected = m.selectedMsg
	return lines
}

// invalidateMessageLines drops the render cache after history changes.
func (m *mainWindowModel) invalidateMessageLines() {
	m.msgVersion++
	if m.renderCache != nil {
		m.renderCache.lines = nil
	}
}

// removePendingMessage drops a locally pending message after delivery.
func (m *mainWindowModel) removePendingMessage(chatID, pendingID string) {
	if chatID == "" || pendingID == "" {
		return
	}
	history := m.messages[chatID]
	kept := make([]api.Message, 0, len(history))
	for _, message := range history {
		if message.MsgID != pendingID {
			kept = append(kept, message)
		}
	}
	m.messages[chatID] = kept
	m.invalidateMessageLines()
}

// mergeLoadedMessages merges a freshly loaded page with local messages that
// arrived while the request was in flight (pending sends and WS pushes newer
// than the page). Older pages already in memory are intentionally dropped,
// because a fresh load means "latest page only".
func mergeLoadedMessages(server, local []api.Message) []api.Message {
	if len(local) == 0 {
		return server
	}
	seen := make(map[string]bool, len(server))
	var maxTs uint64
	for _, message := range server {
		if message.MsgID != "" {
			seen[message.MsgID] = true
		}
		if message.TimestampMs > maxTs {
			maxTs = message.TimestampMs
		}
	}
	var extra []api.Message
	for _, message := range local {
		if message.MsgID == "" || seen[message.MsgID] {
			continue
		}
		if message.Pending || message.TimestampMs > maxTs {
			extra = append(extra, message)
		}
	}
	if len(extra) == 0 {
		return server
	}
	out := make([]api.Message, 0, len(server)+len(extra))
	out = append(out, server...)
	out = append(out, extra...)
	return out
}

// trimHistory bounds the in-memory history per conversation.
func (m *mainWindowModel) trimHistory(chatID string) {
	const maxHistory = 600
	history := m.messages[chatID]
	if len(history) <= maxHistory {
		return
	}
	trimmed := make([]api.Message, maxHistory)
	copy(trimmed, history[len(history)-maxHistory:])
	m.messages[chatID] = trimmed
	m.invalidateMessageLines()
}

// buildMessageLines renders the whole message history for the selected chat.
// It also returns the line offset of every message (for selection scrolling).
func (m mainWindowModel) buildMessageLines(conv *api.Conversation, width int) ([]string, []int) {
	messages := m.messages[conv.ChatID]
	// Reserve two columns on the left for the selection marker so content does
	// not shift horizontally when the selection moves.
	contentWidth := maxInt(8, width-2)
	textWidth := maxInt(8, contentWidth-8)

	var lines []string
	starts := make([]int, 0, len(messages))
	for index, msg := range messages {
		starts = append(starts, len(lines))
		name := msg.Sender.Name
		if name == "" {
			name = "未知用户"
		}
		own := msg.IsOwn() || (m.user != nil && m.user.Data != nil && msg.Sender.ID != "" &&
			msg.Sender.ID == m.user.Data.ID)
		prefix := "  "
		if index == m.selectedMsg {
			prefix = messageSelectionMarkerSt.Render("▌") + " "
		}
		if msg.Recalled {
			tip := lipgloss.PlaceHorizontal(contentWidth, lipgloss.Center,
				messageTipStyle.Render(fmt.Sprintf("「%s」撤回了一条消息", truncate(name, 12))))
			lines = append(lines, prefix+padLine(tip, contentWidth))
			lines = append(lines, padLine("", width))
			continue
		}

		if msg.ContentType == api.ContentTypeTip {
			// 系统提示（设置管理员、上传群文件等）没有发送者，按官方客户端
			// 的样式居中显示，不要渲染成带“未知用户”表头的普通消息。
			tipText := strings.TrimSpace(msg.Content.Text)
			if tipText == "" {
				tipText = strings.TrimSpace(msg.Content.Tip)
			}
			if tipText == "" {
				tipText = "系统提示"
			}
			for _, line := range wrapText(tipText, maxInt(8, contentWidth-4)) {
				centered := lipgloss.PlaceHorizontal(contentWidth, lipgloss.Center,
					messageTipStyle.Render(line))
				lines = append(lines, prefix+padLine(centered, contentWidth))
			}
			lines = append(lines, padLine("", width))
			continue
		}

		header := fmt.Sprintf("%s  %s", truncate(name, 16), formatClock(msg.TimestampMs))
		if msg.Edited {
			header += " (已编辑)"
		}
		if own {
			// Own messages carry the sender name the server knows: in a group
			// this is the member's group nickname, so show it instead of a
			// generic "我".
			display := msg.Sender.Name
			if display == "" {
				display = "我"
			}
			header = fmt.Sprintf("%s  %s", truncate(display, 16), formatClock(msg.TimestampMs))
			if msg.Pending {
				header += " · 发送中…"
			}
			lines = append(lines, prefix+padLine(lipgloss.PlaceHorizontal(contentWidth,
				lipgloss.Right, messageOwnNameSt.Render(header)), contentWidth))
			for _, line := range m.messageBodyLines(msg, textWidth) {
				if line == imageReserveMarker {
					lines = append(lines, imageReserveMarker)
					continue
				}
				if strings.Contains(line, "\x1bP") {
					lines = append(lines, prefix+line)
					continue
				}
				body := lipgloss.PlaceHorizontal(contentWidth, lipgloss.Right,
					messageOwnTextSt.Render(line))
				lines = append(lines, prefix+padLine(body, contentWidth))
			}
		} else {
			lines = append(lines, prefix+padLine(messageNameStyle.Render(header), contentWidth))
			for _, line := range m.messageBodyLines(msg, textWidth) {
				if line == imageReserveMarker {
					lines = append(lines, imageReserveMarker)
					continue
				}
				if strings.Contains(line, "\x1bP") {
					lines = append(lines, prefix+line)
					continue
				}
				lines = append(lines, prefix+padLine(messageTextStyle.Render("  "+line), contentWidth))
			}
		}
		lines = append(lines, padLine("", width))
	}
	return lines, starts
}

// messageBodyLines renders the body of a message as plain wrapped lines.
func (m mainWindowModel) messageBodyLines(msg api.Message, width int) []string {
	var lines []string
	if quote := strings.TrimSpace(msg.Content.QuoteMsgText); quote != "" {
		lines = append(lines, "↪ 引用: "+strings.Join(strings.Fields(quote), " "))
	} else if msg.QuoteMsgID != "" {
		lines = append(lines, "↪ 引用了一条消息")
	}
	switch msg.ContentType {
	case api.ContentTypeText, 0:
		lines = append(lines, wrapText(strings.TrimSpace(msg.Content.Text), width)...)
	case 2: // image
		if imgLines, ok := m.chatImageBodyLines(msg, width); ok {
			lines = append(lines, imgLines...)
			break
		}
		meta := "[图片]"
		if msg.Content.Width > 0 && msg.Content.Height > 0 {
			meta += fmt.Sprintf(" %dx%d", msg.Content.Width, msg.Content.Height)
		}
		if msg.Content.ImageURL != "" {
			meta += " " + truncate(msg.Content.ImageURL, maxInt(8, width/2))
		}
		if url := chatImageURL(msg); url != "" {
			if m.chatImageLoading[url] {
				meta += " · 加载中…"
			} else if m.chatImageFailed[url] {
				meta += " · 加载失败"
			}
		}
		lines = append(lines, meta)
	case 3: // markdown
		if text := strings.TrimSpace(msg.Content.Text); text != "" {
			lines = append(lines, wrapText(renderInline(text), width)...)
		}
	case 4: // file
		name := strings.TrimSpace(msg.Content.FileName)
		if name == "" {
			name = "文件"
		}
		meta := "[文件] " + truncate(name, maxInt(8, width/2))
		if msg.Content.FileSize > 0 {
			meta += " (" + humanBytes(msg.Content.FileSize) + ")"
		}
		lines = append(lines, meta)
		if msg.Content.FileURL != "" {
			lines = append(lines, truncate(msg.Content.FileURL, maxInt(8, width)))
		}
	case 5:
		lines = append(lines, "[表单]")
	case 6: // article card
		cardWidth := width - 2
		if cardWidth > 56 {
			cardWidth = 56
		}
		if cardWidth < 12 {
			cardWidth = maxInt(8, width)
		}
		lines = append(lines, articleCardMessageLines(msg.Content.PostTitle, msg.Content.PostContent, cardWidth)...)
	case 7:
		lines = append(lines, "[表情]")
	case 8: // html
		text := strings.TrimSpace(stripHTMLTags(msg.Content.Text))
		if text == "" {
			text = "[HTML 消息]"
		}
		lines = append(lines, wrapText(text, width)...)
	case 11:
		meta := "[语音]"
		if msg.Content.AudioTime > 0 {
			meta += fmt.Sprintf(" %d 秒", msg.Content.AudioTime)
		}
		lines = append(lines, meta)
	case 10, 12: // 视频（真实服务端用 10 携带 video_url，proto 枚举里没有 10）
		meta := "[视频]"
		if msg.Content.VideoTime > 0 {
			meta += fmt.Sprintf(" %d 秒", msg.Content.VideoTime)
		}
		if msg.Content.VideoURL != "" {
			meta += " " + truncate(msg.Content.VideoURL, maxInt(8, width/2))
		}
		lines = append(lines, meta)
	case 13:
		meta := "[语音通话]"
		if msg.Content.CallStatus != "" {
			meta += " " + msg.Content.CallStatus
		}
		lines = append(lines, meta)
	case 14:
		lines = append(lines, "[卡片消息]")
	default:
		preview := msg.Preview()
		if strings.TrimSpace(preview) == "" {
			preview = "[消息]"
		}
		lines = append(lines, wrapText(preview, width)...)
	}
	if tip := strings.TrimSpace(msg.Content.Tip); tip != "" {
		lines = append(lines, "· "+tip)
	}
	if len(lines) == 0 {
		lines = append(lines, msg.Preview())
	}
	return lines
}

// articlePostID extracts the article ID from a content_type=6 message.
func articlePostID(message api.Message) int64 {
	if message.ContentType != 6 {
		return 0
	}
	postID, err := strconv.ParseInt(strings.TrimSpace(message.Content.PostID), 10, 64)
	if err != nil || postID <= 0 {
		return 0
	}
	return postID
}

// articleCardMessageLines renders an article message as a bordered card with
// the title and the first few non-empty content lines.
func articleCardMessageLines(title, content string, maxWidth int) []string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "文章"
	}
	innerWidth := maxInt(10, maxWidth-4)
	body := []string{articleCardTitleStyle.Render("◆ " + truncate(title, innerWidth-2))}
	preview := articlePreviewLines(content, 3, innerWidth)
	if len(preview) == 0 {
		preview = []string{articleCardMetaStyle.Render("点击查看文章")}
	}
	body = append(body, preview...)
	body = append(body, articleCardMetaStyle.Render("▸ 点击或按 v 查看文章"))
	card := articleCardStyle.Render(strings.Join(body, "\n"))
	return strings.Split(card, "\n")
}

// articlePreviewLines extracts up to maxLines plain preview lines from the
// article markdown, without rendering inline styles.
func articlePreviewLines(content string, maxLines, width int) []string {
	var out []string
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "```") {
			continue
		}
		line = strings.TrimLeft(line, "#>-*+ \t")
		line = strings.ReplaceAll(line, "**", "")
		line = strings.ReplaceAll(line, "__", "")
		line = strings.ReplaceAll(line, "`", "")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, wrapped := range wrapText(line, width) {
			out = append(out, wrapped)
			if len(out) >= maxLines {
				return out
			}
		}
	}
	return out
}

// stripHTMLTags removes HTML tags from a message body.
func stripHTMLTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// humanBytes formats a byte count for display.
func humanBytes(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit && exp < 3; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(size)/float64(div), "KMGTPE"[exp])
}

// chatWidth returns the chat panel width.
func (m mainWindowModel) chatWidth() int {
	inner := m.innerWidth()
	convW := m.convPanelWidth(inner)
	width := inner - sidebarWidth - 2*panelGap - convW
	if width < 10 {
		width = 10
	}
	return width
}

// viewHints returns the bottom hint bar for the current focus.
func (m mainWindowModel) viewHints() string {
	switch m.focus {
	case focusSidebar:
		return sidebarHint()
	case focusSearch:
		return "输入关键词筛选会话 · Enter 跳到列表 · Esc 清空 · Tab 切换焦点"
	case focusConversations:
		return "↑↓ 选择会话 · Enter 打开 · / 搜索 · r 刷新会话 · Tab 切换焦点"
	case focusMessages:
		return "↑↓选·PgUp/Dn滚动·v文章·q引用·f转发·s搜索·i资料·p图·b大图·o缓存·x撤回·Esc返回·Tab 切换焦点"
	default:
		return "输入消息 · Enter 发送 · Esc 到消息列表 · Tab 切换焦点 · Ctrl+C 退出"
	}
}

// ---------------------------------------------------------------------------
// formatting helpers

// formatConversationTime formats the last-message time of a conversation.
func formatConversationTime(conv api.Conversation) string {
	seconds := int64(conv.SendTimestamp)
	if seconds <= 0 && conv.TimestampMs > 0 {
		seconds = int64(conv.TimestampMs / 1000)
	}
	if seconds <= 0 {
		return ""
	}
	t := time.Unix(seconds, 0).In(timeLocation)
	now := timeNow().In(timeLocation)
	switch {
	case t.Format("2006-01-02") == now.Format("2006-01-02"):
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("01-02")
	default:
		return t.Format("2006-01-02")
	}
}

// formatClock formats a millisecond timestamp as HH:MM.
func formatClock(timestampMs uint64) string {
	if timestampMs == 0 {
		return ""
	}
	return time.UnixMilli(int64(timestampMs)).In(timeLocation).Format("15:04")
}

// composeLeftRight joins a styled left and right string to exactly width cells.
func composeLeftRight(width int, left, right string) string {
	gap := width - displayWidth(left) - displayWidth(right)
	if gap < 0 {
		left = truncate(left, maxInt(1, width-displayWidth(right)-1))
		gap = width - displayWidth(left) - displayWidth(right)
	}
	if gap < 0 {
		gap = 0
	}
	return left + strings.Repeat(" ", gap) + right
}

// centerBlock vertically centres a small block inside height lines.
func centerBlock(height, width int, block []string) []string {
	lines := make([]string, 0, height)
	if len(block) > height {
		block = block[:height]
	}
	top := (height - len(block)) / 2
	for i := 0; i < top; i++ {
		lines = append(lines, "")
	}
	for _, line := range block {
		lines = append(lines, lipgloss.PlaceHorizontal(width, lipgloss.Center, line))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}
