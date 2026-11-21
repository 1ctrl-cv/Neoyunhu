package tui

import (
	"testing"

	"yhchat-tui/internal/api"
	"yhchat-tui/internal/config"
)

// TestConcurrentExpiryKeepsSwitchedAccount reproduces two 401 results for the
// same expired token: the second one must not delete the account that the
// first one switched to.
func TestConcurrentExpiryKeepsSwitchedAccount(t *testing.T) {
	ts := newTestServer(t)
	app, store := newTestApp(t, ts)
	loginEmail(t, app)

	expired := store.Data.Token
	other := config.Account{Token: "tok-other", Name: "备用账号", DeviceID: testDeviceID}
	store.Data.Accounts = append(store.Data.Accounts, other)
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}

	app.Update(expiringTokenMsg{token: expired, err: &api.APIError{Code: -101, Msg: "未登录"}})
	if store.Data.Token != other.Token {
		t.Fatalf("active token = %q, want fallback %q", store.Data.Token, other.Token)
	}

	// Second result for the old token arrives after the switch.
	app.Update(expiringTokenMsg{token: expired, err: &api.APIError{Code: -101, Msg: "未登录"}})
	if store.Data.Token != other.Token {
		t.Fatalf("second expiry changed token to %q", store.Data.Token)
	}
	found := false
	for _, account := range store.Data.Accounts {
		if account.Token == other.Token {
			found = true
		}
	}
	if !found {
		t.Fatal("second expiry removed the switched-to account")
	}
}

// TestExpiringTokenMsgCarriesToken verifies the source token is attached so the
// App can discard stale failures.
func TestExpiringTokenMsgCarriesToken(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	cmd := app.chat.handleErr(&api.APIError{Code: -101, Msg: "未登录"}, "加载")
	if cmd == nil {
		t.Fatal("expected expiring token command")
	}
	msg, ok := cmd().(expiringTokenMsg)
	if !ok {
		t.Fatalf("message type = %T", cmd())
	}
	if msg.token != app.chat.token {
		t.Fatalf("msg token = %q, want %q", msg.token, app.chat.token)
	}
}
