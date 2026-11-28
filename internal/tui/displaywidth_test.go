package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// withConsoleWidthMode sets the package-level console width mode for a test and
// restores it afterwards.
func withConsoleWidthMode(t *testing.T, mode ConsoleWidthMode) {
	t.Helper()
	previous := ConsoleWidthModeForTest()
	SetConsoleWidthMode(mode)
	t.Cleanup(func() { SetConsoleWidthMode(previous) })
}

// TestDisplayWidthNarrowMode verifies that without ambiguous-wide rendering the
// measurements are exactly what lipgloss reports (existing terminals).
func TestDisplayWidthNarrowMode(t *testing.T) {
	withConsoleWidthMode(t, ConsoleWidthMode{})

	cases := map[string]int{
		"":                       0,
		"···":                    3,
		"……":                     2,
		"…":                      1,
		"●":                      1,
		"→":                      1,
		"Ж":                      1,
		"“”":                     2,
		"中":                      2,
		"───":                    3,
		"│":                      1,
		"😊":                      2,
		"\x1b[31m…\x1b[0m":       1,
		"\x1b[1;38;5;2m中\x1b[0m": 2,
	}
	for input, want := range cases {
		if got := displayWidth(input); got != want {
			t.Errorf("displayWidth(%q) = %d, want %d", input, got, want)
		}
		if got := lipgloss.Width(input); got != want {
			t.Errorf("lipgloss.Width(%q) = %d, want %d", input, got, want)
		}
	}
}

// TestDisplayWidthAmbiguousWideMode verifies the compensation applied on the
// Windows Console Host with a CJK font: ambiguous characters take two cells
// while box-drawing characters stay halfwidth.
func TestDisplayWidthAmbiguousWideMode(t *testing.T) {
	withConsoleWidthMode(t, ConsoleWidthMode{AmbiguousWide: true})

	cases := map[string]int{
		"":                       0,
		"···":                    6,
		"……":                     4,
		"…":                      2,
		"●":                      2,
		"→":                      2,
		"Ж":                      2,
		"“”":                     4,
		"中":                      2,
		"😊":                      2,
		"🅥":                      2, // emoji-like: lipgloss already counts two cells
		"───":                    3, // box drawing is halfwidth in the console font
		"│":                      1,
		"\x1b[31m…\x1b[0m":       2,
		"\x1b[1;38;5;2mЖ\x1b[0m": 2,
		"a…b":                    4,
	}
	for input, want := range cases {
		if got := displayWidth(input); got != want {
			t.Errorf("displayWidth(%q) = %d, want %d", input, got, want)
		}
	}
}

// TestDisplayWidthBoxWideMode covers console fonts that also draw box drawing
// characters fullwidth.
func TestDisplayWidthBoxWideMode(t *testing.T) {
	withConsoleWidthMode(t, ConsoleWidthMode{AmbiguousWide: true, BoxWide: true})
	cases := map[string]int{
		"───": 6,
		"│":   2,
		"…":   2,
		"中":   2,
	}
	for input, want := range cases {
		if got := displayWidth(input); got != want {
			t.Errorf("displayWidth(%q) = %d, want %d", input, got, want)
		}
	}
}

// TestTruncateDisplayRespectsWideAmbiguousCells ensures width-aware truncation
// never emits a line that the console would wrap.
func TestTruncateDisplayRespectsWideAmbiguousCells(t *testing.T) {
	withConsoleWidthMode(t, ConsoleWidthMode{AmbiguousWide: true})
	cases := []struct {
		input string
		max   int
		tail  string
	}{
		{"……", 3, "…"},
		{"a……b", 6, "…"},
		{"логикатеКсус:文章消息", 12, "…"},
		{"\x1b[31m……\x1b[0m", 5, "…"},
	}
	for _, tc := range cases {
		got := truncateDisplay(tc.input, tc.max, tc.tail)
		if w := displayWidth(got); w > tc.max {
			t.Errorf("truncateDisplay(%q, %d) = %q width %d", tc.input, tc.max, got, w)
		}
	}
}

// TestPadDisplayRespectsWideAmbiguousCells checks padding targets the console
// cell count.
func TestPadDisplayRespectsWideAmbiguousCells(t *testing.T) {
	withConsoleWidthMode(t, ConsoleWidthMode{AmbiguousWide: true})
	for _, input := range []string{"中a", "a…b", "логикатеКсус"} {
		got := padDisplay(input, 12)
		if w := displayWidth(got); w != 12 {
			t.Errorf("padDisplay(%q, 12) = %q width %d, want 12", input, got, w)
		}
	}
	if got := padDisplay("……………", 5); displayWidth(got) > 5 {
		t.Errorf("padDisplay overflow = %q width %d", got, displayWidth(got))
	}
}

// TestViewFitsWithAmbiguousWideConsole is a regression test for the Windows
// Console Host bug: server-provided nicknames/previews contain ambiguous
// characters (Cyrillic, ellipsis, middle dot, arrows), which the console draws
// two cells wide. The frame must still fit, otherwise the alt screen scrolls and
// the header/footer desynchronize.
func TestViewFitsWithAmbiguousWideConsole(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if len(app.chat.filtered) == 0 {
		t.Fatal("no filtered conversations")
	}
	app.chat.filtered[0].Name = "логикатеКсус…群"
	app.chat.filtered[0].ChatContent = `{"text":"…·●→“引号”"}`
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	withConsoleWidthMode(t, ConsoleWidthMode{AmbiguousWide: true})
	view := app.View()
	lines := strings.Split(view, "\n")
	if len(lines) != 30 {
		t.Fatalf("view height = %d, want 30", len(lines))
	}
	// screenChrome keeps the last column free, so every line must be 99 cells.
	for i, line := range lines {
		width := displayWidth(line)
		if width != 99 && width != 100 {
			t.Errorf("line %d display width = %d, want 99: %q", i, width, line)
		}
		if width > 100 {
			t.Errorf("line %d overflows the terminal: width %d", i, width)
		}
	}
}
