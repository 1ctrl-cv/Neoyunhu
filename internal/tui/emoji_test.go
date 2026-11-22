package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestEmojiSurrogatePairIsCombined reproduces the Windows console input path:
// non-BMP characters arrive as two UTF-16 surrogate KeyMsg events.
func TestEmojiSurrogatePairIsCombined(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.focus = focusInput
	app.chat.input.Focus()

	// High surrogate first (no character should be inserted yet).
	app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0xD83D}})
	if got := app.chat.input.Value(); got != "" {
		t.Fatalf("half an emoji was inserted: %q", got)
	}
	// Low surrogate completes U+1F600.
	app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0xDE00}})
	if got := app.chat.input.Value(); got != "😀" {
		t.Fatalf("input = %q, want 😀", got)
	}
}

// TestEmojiIsSentToServer verifies the combined emoji reaches the wire.
func TestEmojiIsSentToServer(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.focus = focusInput
	app.chat.input.Focus()
	app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0xD83D}})
	app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{0xDE00}})

	cmd := sendKey(t, app, tea.KeyEnter)
	msg := waitFor[messageSentMsg](t, cmd)
	app.Update(msg)

	ts.mu.Lock()
	defer ts.mu.Unlock()
	if len(ts.sentMessages) == 0 {
		t.Fatal("no message reached the mock server")
	}
	if got := ts.sentMessages[len(ts.sentMessages)-1].Text; got != "😀" {
		t.Fatalf("sent text = %q, want 😀", got)
	}
}
