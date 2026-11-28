package tui

import (
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// The classic Windows Console Host (conhost.exe) with a CJK font renders some
// Unicode characters wider than lipgloss measures them: characters whose East
// Asian Width property is "A" (ambiguous) — the ellipsis, the middle dot, the
// black circle, arrows, curly quotes, Cyrillic/Greek letters, … — take two
// cells there, while lipgloss/uniseg count one. Box-drawing and block-element
// characters are the exception: conhost draws them halfwidth.
//
// A frame line that is measured as exactly terminal-width while one or more
// such characters are on it therefore overflows the window by one cell per
// character, wraps, scrolls the alternate screen and desynchronizes the Bubble
// Tea renderer (lost header, shifted rows, ghost fragments). Windows Terminal
// and the usual Unix terminals render ambiguous characters as one cell, so the
// compensation must be detected at runtime (DetectConsoleWidthMode) instead of
// being applied unconditionally.
var consoleWidthMode ConsoleWidthMode

// ConsoleWidthMode describes the cell widths the running terminal assigns to
// East Asian "ambiguous" and box-drawing characters.
type ConsoleWidthMode struct {
	// AmbiguousWide is true when ambiguous characters occupy two cells.
	AmbiguousWide bool
	// BoxWide is true when box-drawing/block characters occupy two cells.
	BoxWide bool
}

// SetConsoleWidthMode stores the detected terminal width mode.
func SetConsoleWidthMode(mode ConsoleWidthMode) {
	consoleWidthMode = mode
}

// ConsoleWidthModeForTest returns the current mode; tests use it to save and
// restore the global state.
func ConsoleWidthModeForTest() ConsoleWidthMode {
	return consoleWidthMode
}

// displayWidth returns the number of terminal cells s occupies. It is a drop-in
// replacement for lipgloss.Width that additionally compensates for terminals
// which draw East Asian ambiguous characters as two cells.
func displayWidth(s string) int {
	width := lipgloss.Width(s)
	if consoleWidthMode == (ConsoleWidthMode{}) {
		return width
	}
	return width + ambiguousExtraCells(s)
}

// displayWidthRune returns the number of cells a single rune occupies in the
// current console width mode. It is used by width-aware wrapping/truncation
// helpers; ANSI escapes are not runes and never reach this function.
func displayWidthRune(r rune) int {
	base := runeBaseWidth(r)
	if r < 0x80 {
		return base
	}
	if extraWideRune(r) {
		return base + 1
	}
	return base
}

// ambiguousExtraCells counts the extra cells the terminal adds for ambiguous
// characters in an ANSI-styled string.
func ambiguousExtraCells(s string) int {
	extra := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			i = ansiEscapeEnd(s, i)
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r < 0x80 {
			continue
		}
		if extraWideRune(r) {
			extra++
		}
	}
	return extra
}

// extraWideRune reports whether lipgloss counts r as one cell while the
// current terminal draws it as two.
func extraWideRune(r rune) bool {
	if !isEastAsianAmbiguous(r) {
		return false
	}
	if isBoxDrawingRune(r) {
		return consoleWidthMode.BoxWide
	}
	return consoleWidthMode.AmbiguousWide && runeBaseWidth(r) == 1
}

// isBoxDrawingRune reports whether r belongs to the box-drawing or block
// element blocks, which typical CJK console fonts render halfwidth.
func isBoxDrawingRune(r rune) bool {
	return r >= 0x2500 && r <= 0x259F
}

// runeBaseWidth caches lipgloss.Width for a single rune. The cache keeps
// rendering cheap: only ambiguous characters are looked up per frame.
var runeBaseWidthCache sync.Map // map[rune]int

func runeBaseWidth(r rune) int {
	if r < 0x80 {
		return 1
	}
	if cached, ok := runeBaseWidthCache.Load(r); ok {
		return cached.(int)
	}
	width := lipgloss.Width(string(r))
	runeBaseWidthCache.Store(r, width)
	return width
}

// ansiEscapeEnd returns the index just past the escape sequence starting at s[i]
// (s[i] must be ESC). Only CSI/OSC sequences produced by lipgloss occur in our
// strings; anything unexpected is skipped conservatively.
func ansiEscapeEnd(s string, i int) int {
	j := i + 1
	if j >= len(s) {
		return len(s)
	}
	switch s[j] {
	case '[':
		j++
		for j < len(s) {
			c := s[j]
			j++
			if c >= 0x40 && c <= 0x7e {
				return j
			}
		}
		return len(s)
	case ']':
		j++
		for j < len(s) {
			if s[j] == 0x07 {
				return j + 1
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2
			}
			j++
		}
		return len(s)
	default:
		return min(len(s), i+2)
	}
}

// truncateDisplay truncates an ANSI-styled string to at most max terminal cells
// (in the current console width mode) and appends tail. It never measures
// ambiguous characters as one cell when the terminal uses two, so the result
// cannot wrap on that terminal.
func truncateDisplay(s string, max int, tail string) string {
	if max <= 0 {
		return ""
	}
	if displayWidth(s) <= max {
		return s
	}
	tailWidth := displayWidth(tail)
	if tailWidth > max {
		tail = ""
		tailWidth = 0
	}
	limit := max - tailWidth
	var b strings.Builder
	b.Grow(len(s))
	used := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			j := ansiEscapeEnd(s, i)
			b.WriteString(s[i:j])
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		w := displayWidthRune(r)
		if used+w > limit {
			break
		}
		b.WriteString(s[i : i+size])
		used += w
		i += size
	}
	return b.String() + tail
}

// padDisplay pads an ANSI-styled string with spaces to exactly width terminal
// cells, truncating with a tail when it is wider. It is the width-mode-aware
// equivalent of the old lipgloss-based padding.
func padDisplay(s string, width int) string {
	if width <= 0 {
		return ""
	}
	current := displayWidth(s)
	if current > width {
		s = truncateDisplay(s, width, "…")
		current = displayWidth(s)
		if current > width {
			s = truncateDisplay(s, width, "")
			current = displayWidth(s)
		}
	}
	if current >= width {
		return s
	}
	return s + strings.Repeat(" ", width-current)
}
