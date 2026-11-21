package tui

import (
	"testing"

	"yhchat-tui/internal/config"
)

// TestDeleteCurrentAccountWithFallback verifies that deleting the active
// account clears its token and switches to another saved account.
func TestDeleteCurrentAccountWithFallback(t *testing.T) {
	ts := newTestServer(t)
	app, store := newTestApp(t, ts)
	loginEmail(t, app)

	current := store.Data.Token
	if current == "" {
		t.Fatal("login did not store a token")
	}
	other := config.Account{Token: "tok-other", Name: "另一个账号", DeviceID: testDeviceID}
	store.Data.Accounts = append(store.Data.Accounts, other)
	if err := store.Save(); err != nil {
		t.Fatal(err)
	}

	app.Update(deleteAccountMsg{token: current})
	if store.Data.Token != other.Token {
		t.Fatalf("active token = %q, want %q", store.Data.Token, other.Token)
	}
	for _, account := range store.Data.Accounts {
		if account.Token == current {
			t.Fatal("deleted account still present in config")
		}
	}
	if app.screen != screenSplash {
		t.Fatalf("screen = %v, want splash while re-authenticating", app.screen)
	}
}

// TestDeleteLastAccountClearsToken verifies the no-fallback branch that used
// to be unreachable.
func TestDeleteLastAccountClearsToken(t *testing.T) {
	ts := newTestServer(t)
	app, store := newTestApp(t, ts)
	loginEmail(t, app)

	current := store.Data.Token
	app.Update(deleteAccountMsg{token: current})
	if store.Data.Token != "" {
		t.Fatalf("token = %q after deleting the last account, want empty", store.Data.Token)
	}
	if len(store.Data.Accounts) != 0 {
		t.Fatalf("accounts = %+v, want empty", store.Data.Accounts)
	}
	if app.screen != screenLogin {
		t.Fatalf("screen = %v, want login", app.screen)
	}
}
