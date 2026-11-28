package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"neoyunhu/internal/api"
)

// TestSanitizeDisplayText checks terminal-width-mismatched characters are
// removed or flattened before lines are measured and padded.
func TestSanitizeDisplayText(t *testing.T) {
	input := "a\u2028b\u2029c\u0085d\te\r\nf\u200d\ufe0f\U0001F3FB😊" +
		// Bidi controls and other zero-width format runes: lipgloss measures
		// them as 0 cells, but Windows Console Host draws some as a full cell.
		"\u202d\u202e\u202c\u2066\u2067\u2069\u200e\u200f\u200b\ufeff\u00ad\u0301中"
	got := sanitizeDisplayText(input)
	for _, forbidden := range []string{
		"\u2028", "\u2029", "\u0085", "\t", "\r", "\n", "\u200d", "\ufe0f", "\U0001F3FB",
		"\u202d", "\u202e", "\u202c", "\u2066", "\u2067", "\u2069",
		"\u200e", "\u200f", "\u200b", "\ufeff", "\u00ad", "\u0301",
	} {
		if strings.Contains(got, forbidden) {
			t.Errorf("sanitized text still contains %q: %q", forbidden, got)
		}
	}
	if !strings.Contains(got, "😊") {
		t.Errorf("base emoji was removed: %q", got)
	}
	if !strings.Contains(got, "中") {
		t.Errorf("CJK text was removed: %q", got)
	}
}

// TestSanitizeDisplayLinesDropsZeroWidthRunes ensures the wrapping variant uses
// the same zero-width filtering as the single-line variant.
func TestSanitizeDisplayLinesDropsZeroWidthRunes(t *testing.T) {
	got := sanitizeDisplayLines("双向\u202e控制\u202c\n第二行\u2067\u2066")
	for _, forbidden := range []string{"\u202e", "\u202c", "\u2067", "\u2066"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("sanitized lines still contain %q: %q", forbidden, got)
		}
	}
	if !strings.Contains(got, "双向控制") || !strings.Contains(got, "第二行") {
		t.Errorf("visible text was damaged: %q", got)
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

// TestViewWithBidiControlTextStillFits is a regression test for server data
// that contains bidi controls (U+202D/202E/2066/2067 etc.) inside nicknames and
// message previews. lipgloss measures them as zero cells while the Windows
// Console Host may draw them as a cell, which wraps the line and desynchronizes
// the whole frame (header lost, rows shifted).
func TestViewWithBidiControlTextStillFits(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if len(app.chat.filtered) == 0 {
		t.Fatal("no filtered conversations")
	}

	app.chat.filtered[0].Name = "云湖\u202d\u2067~喵\u2067\u202d群"
	app.chat.filtered[0].ChatContent = `{"text":"双向\u202e控制\u202c字符"}`
	if app.chat.selectedConv() == nil {
		t.Fatal("no selected conversation")
	}

	view := app.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 30 {
		t.Fatalf("view height = %d, want 30", len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > 100 {
			t.Errorf("line %d width %d > 100: %q", i, w, line)
		}
		for _, forbidden := range []string{"\u202d", "\u202e", "\u202c", "\u2066", "\u2067"} {
			if strings.Contains(line, forbidden) {
				t.Errorf("line %d still contains zero-width control %q", i, forbidden)
			}
		}
	}
	if !strings.Contains(view, "云湖~喵群") {
		t.Error("sanitized conversation name missing from view")
	}
	if !strings.Contains(view, "双向控制字符") {
		t.Error("sanitized preview text missing from view")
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
