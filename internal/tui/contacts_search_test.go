package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestContactsSearchAcceptsInput guards the regression where "/" only changed
// the pane focus but never focused the textinput, so typing was dropped.
func TestContactsSearchAcceptsInput(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	switchToSection(t, app, sectionContacts)

	sendKeyRunes(t, app, '/')
	if !app.contacts.search.Focused() {
		t.Fatal("contacts search input is not focused")
	}
	sendKeyRunes(t, app, '小')
	if got := app.contacts.search.Value(); got != "小" {
		t.Fatalf("search value = %q, want 小", got)
	}

	sendKey(t, app, tea.KeyEsc)
	if app.contacts.search.Focused() {
		t.Fatal("search input should be blurred after esc")
	}
	if got := app.contacts.search.Value(); got != "" {
		t.Fatalf("search value = %q after esc, want empty", got)
	}
}
