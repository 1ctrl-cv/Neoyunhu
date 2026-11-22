package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"yhchat-tui/internal/api"
)

// TestSanitizeDisplayText checks terminal-width-mismatched characters are
// removed or flattened before lines are measured and padded.
func TestSanitizeDisplayText(t *testing.T) {
	input := "a\u2028b\u2029c\u0085d\te\r\nf\u200d\ufe0f\U0001F3FB😊"
	got := sanitizeDisplayText(input)
	for _, forbidden := range []string{"\u2028", "\u2029", "\u0085", "\t", "\r", "\n", "\u200d", "\ufe0f", "\U0001F3FB"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("sanitized text still contains %q: %q", forbidden, got)
		}
	}
	if !strings.Contains(got, "😊") {
		t.Errorf("base emoji was removed: %q", got)
	}
}

// TestPadLineHandlesEmojiSequences verifies padding stays width-consistent and
// drops modifier code points that terminals measure differently.
func TestPadLineHandlesEmojiSequences(t *testing.T) {
	got := padLine("😊\u200d😊", 4)
	if strings.Contains(got, "\u200d") {
		t.Fatalf("ZWJ was not removed: %q", got)
	}
	if w := lipgloss.Width(got); w != 4 {
		t.Fatalf("padded width = %d, want 4: %q", w, got)
	}
}

// TestWrapTextSplitsUnicodeLineSeparators ensures terminal line breaks become
// real wrapped lines instead of uncounted physical rows.
func TestWrapTextSplitsUnicodeLineSeparators(t *testing.T) {
	lines := wrapText("first\u2028second", 20)
	if len(lines) != 2 || lines[0] != "first" || lines[1] != "second" {
		t.Fatalf("wrapText = %q", lines)
	}
}

// TestViewWithWidthMismatchedTextStillFits is a regression test for the
// framebuffer desync caused by a line being one physical row too tall.
func TestViewWithWidthMismatchedTextStillFits(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	conv := app.chat.selectedConv()
	if conv == nil {
		t.Fatal("no selected conversation")
	}
	app.chat.messages[conv.ChatID] = append(app.chat.messages[conv.ChatID], api.Message{
		MsgID:       "wide-emoji",
		Direction:   "left",
		Sender:      api.Sender{ID: testUserChatID, Name: "小明"},
		ContentType: api.ContentTypeText,
		Content:     api.MessageContent{Text: "家庭 😊\u200d😊\u2028下一行 👨\u200d👩\u200d👧"},
		TimestampMs: 1710000099000,
	})
	app.chat.invalidateMessageLines()
	view := app.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 24 {
		t.Fatalf("view height = %d, want 24", len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > 80 {
			t.Errorf("line %d width %d > 80: %q", i, w, line)
		}
		for _, forbidden := range []string{"\u2028", "\u200d", "\ufe0f"} {
			if strings.Contains(line, forbidden) {
				t.Errorf("line %d still contains %q", i, forbidden)
			}
		}
	}
}
