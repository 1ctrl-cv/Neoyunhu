package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"yhchat-tui/internal/api"
	"yhchat-tui/internal/config"
)

// TestHomeGenderTabsReachable verifies Tab reaches the gender selector in the
// profile edit form (it used to be swallowed by the generic field branch).
func TestHomeGenderTabsReachable(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.home.userData = &api.UserData{Gender: 1, Introduction: "hi"}
	app.home.detail = detailFormUserData
	app.home.initFields([]fieldSpec{{Value: "hi"}, {Value: ""}, {Value: ""}})
	app.home.focus = profileDetail
	app.screen = screenHome
	app.Update(tea.KeyMsg{Type: tea.KeyTab})
	app.Update(tea.KeyMsg{Type: tea.KeyTab})
	app.Update(tea.KeyMsg{Type: tea.KeyTab})
	if !app.home.userDataTabsFocus {
		t.Fatal("Tab could not reach the gender tabs")
	}
}

// TestHomeLogoutShortcutNeedsConfirmation ensures the menu shortcut does not
// log out immediately.
func TestHomeLogoutShortcutNeedsConfirmation(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	app.screen = screenHome
	app.home.focus = profileMenu

	cmd := sendKeyRunes(t, app, 'l')
	if cmd != nil {
		t.Fatal("logout shortcut returned a command instead of opening confirmation")
	}
	if app.home.detail != detailLogoutConfirm {
		t.Fatalf("detail = %v, want logout confirmation", app.home.detail)
	}
}

// TestHomeAccountDeleteNeedsConfirmation verifies "d" needs a second press.
func TestHomeAccountDeleteNeedsConfirmation(t *testing.T) {
	ts := newTestServer(t)
	app, store := newTestApp(t, ts)
	loginEmail(t, app)
	store.Data.Accounts = append(store.Data.Accounts, config.Account{Token: "other", Name: "B"})
	app.home = app.home.withAccounts(store.AccountList())
	app.screen = screenHome
	app.home.detail = detailAccounts
	app.home.accountIndex = 0
	app.home.focus = profileDetail

	if cmd := sendKeyRunes(t, app, 'd'); cmd != nil {
		t.Fatal("first d should only arm the confirmation")
	}
	if !app.home.accountDeleteConfirm {
		t.Fatal("delete confirmation was not armed")
	}
	if cmd := sendKeyRunes(t, app, 'd'); cmd == nil {
		t.Fatal("second d should emit deleteAccountMsg")
	}
}
