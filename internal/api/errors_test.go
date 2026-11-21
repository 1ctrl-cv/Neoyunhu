package api

import (
	"errors"
	"strings"
	"testing"
)

func TestIsSessionExpiredHTTPStatus(t *testing.T) {
	for _, status := range []int{401, 403} {
		if !IsSessionExpired(&APIError{HTTPStatus: status}) {
			t.Errorf("HTTP %d should be treated as session expiry", status)
		}
	}
	if IsSessionExpired(&APIError{HTTPStatus: 500}) {
		t.Error("HTTP 500 must not be treated as session expiry")
	}
	if IsSessionExpired(errors.New("network down")) {
		t.Error("plain error must not be treated as session expiry")
	}
}

func TestFriendlyMessagePrefersServerMessage(t *testing.T) {
	err := &APIError{Code: -1, Msg: "密码错误", HTTPStatus: 400}
	msg := FriendlyMessage(err)
	if !strings.Contains(msg, "密码错误") {
		t.Fatalf("FriendlyMessage = %q, want the server message", msg)
	}
	if !strings.Contains(msg, "HTTP 400") {
		t.Fatalf("FriendlyMessage = %q, want the HTTP status", msg)
	}

	generic := FriendlyMessage(&APIError{HTTPStatus: 502})
	if !strings.Contains(generic, "HTTP 502") {
		t.Fatalf("generic FriendlyMessage = %q", generic)
	}
}
