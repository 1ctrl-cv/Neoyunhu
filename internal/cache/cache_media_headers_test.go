package cache

import (
	"net/http"
	"testing"
)

func TestMediaHostNeedsReferer(t *testing.T) {
	cases := []struct {
		host string
		want bool
	}{
		{"chat-img.jwznb.com", true},
		{"jwznb.com", true},
		{"chat.yhchat.com", true},
		{"chat-go.jwzhd.com", true},
		{"example.com", false},
		{"jwznb.com.evil.test", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := mediaHostNeedsReferer(tc.host); got != tc.want {
			t.Errorf("mediaHostNeedsReferer(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

func TestApplyMediaHeaders(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://chat-img.jwznb.com/f/test.jpg", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	applyMediaHeaders(req)
	if got := req.Header.Get("User-Agent"); got == "" {
		t.Error("missing User-Agent")
	}
	if got := req.Header.Get("Referer"); got != "https://chat.yhchat.com/" {
		t.Errorf("Referer = %q, want the web client referer", got)
	}

	other, err := http.NewRequest(http.MethodGet, "https://example.com/a.png", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	applyMediaHeaders(other)
	if got := other.Header.Get("Referer"); got != "" {
		t.Errorf("unexpected Referer for third-party host: %q", got)
	}
}
