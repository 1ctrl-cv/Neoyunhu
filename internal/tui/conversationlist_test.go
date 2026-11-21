package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestConversationStatusLineIsNotClickable ensures the bottom status row does
// not select a conversation outside the visible list.
func TestConversationStatusLineIsNotClickable(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	app.chat.focus = focusConversations
	app.chat.selected = 0
	app.chat.convOffset = 0

	x := chromePadX + sidebarWidth + panelGap + 2
	y := 2 + app.chat.bodyHeight() - 1
	app.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if app.chat.selected != 0 {
		t.Fatalf("status line click changed selection to %d", app.chat.selected)
	}
}

// TestConversationListRendersFromOffset ensures a scrolled conversation list
// renders whole two-line rows starting at the stored conversation offset.
func TestConversationListRendersFromOffset(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	if len(app.chat.filtered) < 2 {
		t.Skip("mock server does not have at least two conversations")
	}
	app.chat.convOffset = 1
	lines := app.chat.conversationLines(app.chat.bodyHeight(), 30)
	second := app.chat.conversationRow(app.chat.filtered[1], false, 30)
	if len(lines) < 4 || lines[2] != padLine(second[0], 30) || lines[3] != padLine(second[1], 30) {
		t.Fatalf("list did not start at conversation offset 1: %q", lines[:2])
	}
}
