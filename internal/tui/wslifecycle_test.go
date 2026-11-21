package tui

import (
	"testing"

	"yhchat-tui/internal/api"
)

// TestAddAccountStopsOldWebSocket ensures the previous account's realtime
// connection is closed before the login screen opens.
func TestAddAccountStopsOldWebSocket(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	old := api.NewWSClient(app.client.BaseURL, api.WSLoginInfo{
		UserID: "u-1", Token: "tok-1", Platform: "windows", DeviceID: "dev-1",
	})
	app.ws = old
	app.chat.ws = old

	app.Update(addAccountMsg{})
	if app.ws != nil {
		t.Fatal("old websocket was not stopped")
	}
	if app.chat.ws != nil {
		t.Fatal("chat model still references the old websocket")
	}
	if app.screen != screenLogin {
		t.Fatalf("screen = %v, want login", app.screen)
	}
}

// TestStaleWSEventDoesNotClearNewClient verifies that a closed event from a
// replaced connection cannot nil out the current websocket.
func TestStaleWSEventDoesNotClearNewClient(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	login := api.WSLoginInfo{UserID: "u-1", Token: "tok-1", Platform: "windows", DeviceID: "dev-1"}
	current := api.NewWSClient(app.client.BaseURL, login)
	stale := api.NewWSClient(app.client.BaseURL, login)
	app.ws = current
	app.chat.ws = current

	app.Update(wsEventMsg{ws: stale, closed: true})
	if app.ws != current || app.chat.ws != current {
		t.Fatal("stale close event cleared the current websocket")
	}

	app.Update(wsEventMsg{ws: current, closed: true})
	if app.ws != nil || app.chat.ws != nil {
		t.Fatal("current close event did not clear the websocket")
	}
}
