package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// sanitizeDisplayText normalizes text that goes into a single terminal line.
//
// Terminals disagree with Go's width calculation for a few characters. In a
// full-screen Bubble Tea layout one such disagreement makes the frame one
// physical row too tall, which scrolls the header off and desynchronizes the
// renderer (duplicated/shifted content). The main offenders are:
//
//   - Unicode line/paragraph separators and NEL, which terminals treat as line
//     breaks while Go/lipgloss treat them as inline runes;
//   - emoji modifier sequences (skin tones, ZWJ joins, variation selectors):
//     lipgloss measures the whole grapheme as width 2 while many terminals
//     render each code point separately;
//   - control characters (tabs expand to tab stops, CR/NUL corrupt the line);
//   - zero-width runes such as bidi controls (U+202A–U+202E, U+2066–U+2069),
//     zero-width spaces and combining marks: lipgloss measures them as 0 cells
//     but the Windows Console Host draws them as a full cell, so a line that
//     is measured as exactly terminal-width still wraps and desyncs the frame.
//     Chat data from the server does contain such runes in nicknames.
//
// ANSI escape sequences produced by our own styles are preserved so already
// styled lines can be sanitized again by padLine/truncate.
func sanitizeDisplayText(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\x1b':
			// Keep ANSI escapes emitted by lipgloss styles.
			b.WriteRune(r)
		case r == '\n' || r == '\r' || r == '\t' || r == '\u2028' || r == '\u2029' || r == '\u0085':
			b.WriteByte(' ')
		case r == '\u200d' || r == '\ufe0e' || r == '\ufe0f' || r == '\u20e3':
			// Drop ZWJ / variation selectors / combining keycaps.
		case r >= 0x1F3FB && r <= 0x1F3FF:
			// Drop skin tone modifiers.
		case r >= 0xE0020 && r <= 0xE007F:
			// Drop emoji tag characters (subdivision flags).
		case r < 0x20 || r == 0x7f:
			b.WriteByte(' ')
		case isZeroWidthRune(r):
			// Drop runes the terminal may draw as a full cell even though
			// lipgloss measures them as zero width.
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// isZeroWidthRune reports whether lipgloss measures r as zero terminal cells.
// Such runes cannot be padded reliably: Windows Console Host renders some of
// them (notably bidi controls) as one cell, which makes a "full width" line
// wrap and shifts every later row.
func isZeroWidthRune(r rune) bool {
	if r < 0x80 {
		return false
	}
	return lipgloss.Width(string(r)) == 0
}

// sanitizeDisplayLines is like sanitizeDisplayText but keeps real line breaks
// for wrapping: vertical separators become '\n' so wrapText splits them.
func sanitizeDisplayLines(s string) string {
	s = strings.ReplaceAll(s, "\u2028", "\n")
	s = strings.ReplaceAll(s, "\u2029", "\n")
	s = strings.ReplaceAll(s, "\u0085", "\n")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\x1b':
			b.WriteRune(r)
		case r == '\n':
			b.WriteByte('\n')
		case r == '\t':
			b.WriteByte(' ')
		case r == '\u200d' || r == '\ufe0e' || r == '\ufe0f' || r == '\u20e3':
		case r >= 0x1F3FB && r <= 0x1F3FF:
		case r >= 0xE0020 && r <= 0xE007F:
		case r < 0x20 || r == 0x7f:
			b.WriteByte(' ')
		case isZeroWidthRune(r):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
