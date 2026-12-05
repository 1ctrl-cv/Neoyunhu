package tui

import (
	"strings"
)

// chromePadX is the horizontal padding of the full-screen frame.
const chromePadX = 2

// terminalHeightInset shaves reserved rows from the bottom of the layout.
// Windows Console Host scrolls the alt screen by one row when a frame exactly
// fills the window, which shifts the header off-screen and desyncs subsequent
// partial repaints. Keeping one row free avoids that.
var terminalHeightInset int

// SetTerminalHeightInset configures the reserved-row count (0 disables it).
// It is set by the platform entry point before the Bubble Tea program starts.
func SetTerminalHeightInset(rows int) {
	if rows < 0 {
		rows = 0
	}
	terminalHeightInset = rows
}

// screenSize normalizes a possibly unknown terminal size to usable defaults.
func screenSize(width, height int) (int, int) {
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	if terminalHeightInset > 0 {
		height = maxInt(8, height-terminalHeightInset)
	}
	return width, height
}

// layoutHeight counts rendered rows of a body slice; entries may be
// multi-line strings (inputs and buttons render their own border rows).
func layoutHeight(entries []string) int {
	total := 0
	for _, entry := range entries {
		total += strings.Count(entry, "\n") + 1
	}
	return total
}

// flattenLines expands multi-line entries into single lines.
func flattenLines(entries []string) []string {
	lines := make([]string, 0, len(entries)+8)
	for _, entry := range entries {
		lines = append(lines, strings.Split(entry, "\n")...)
	}
	return lines
}

// wrapText wraps s to lines of at most width terminal cells. It works for CJK
// text (which has no spaces) and keeps explicit newlines.
func wrapText(s string, width int) []string {
	if width <= 0 {
		return []string{sanitizeDisplayText(s)}
	}
	s = sanitizeDisplayLines(s)
	var lines []string
	for _, paragraph := range strings.Split(s, "\n") {
		if paragraph == "" {
			lines = append(lines, "")
			continue
		}
		var line strings.Builder
		lineWidth := 0
		for _, r := range paragraph {
			w := displayWidthRune(r)
			if lineWidth+w > width && line.Len() > 0 {
				lines = append(lines, line.String())
				line.Reset()
				lineWidth = 0
			}
			line.WriteRune(r)
			lineWidth += w
		}
		if line.Len() > 0 {
			lines = append(lines, line.String())
		}
	}
	return lines
}

// screenChrome composes a screen that fills the whole terminal:
//
//	row 0        header: left title, right status
//	row 1        full-width rule
//	rows 2..h-3  body, vertically centred inside the available space
//	row h-2      full-width rule
//	row h-1      keyboard hint bar
//
// Every returned line is exactly width cells wide and the result has exactly
// height lines, so the UI uses the entire terminal. Body lines that do not fit
// are dropped (only possible on extremely short terminals).
func screenChrome(width, height int, headerLeft, headerRight string, body []string, hint string) string {
	return screenChromeAligned(width, height, headerLeft, headerRight, body, hint, false)
}

// screenChromeTop is screenChrome with the body aligned to the top of the body
// area instead of being vertically centred.
func screenChromeTop(width, height int, headerLeft, headerRight string, body []string, hint string) string {
	return screenChromeAligned(width, height, headerLeft, headerRight, body, hint, true)
}

func screenChromeAligned(width, height int, headerLeft, headerRight string, body []string, hint string, topAligned bool) string {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	padX := chromePadX
	inner := width - 2*padX
	if inner < 8 {
		padX = 1
		inner = width - 2*padX
	}
	if inner < 1 {
		padX = 0
		inner = width
	}

	lines := make([]string, 0, height)
	rule := separator(width)

	// Header row.
	left := truncate(headerLeft, inner)
	right := truncate(headerRight, inner)
	gap := inner - displayWidth(left) - displayWidth(right)
	if gap < 1 {
		right = ""
		gap = maxInt(0, inner-displayWidth(left))
	}
	lines = append(lines, strings.Repeat(" ", padX)+left+
		strings.Repeat(" ", gap)+right+strings.Repeat(" ", padX))
	lines = append(lines, rule)

	// Body area.
	bodySpace := height - 4
	if bodySpace < 0 {
		bodySpace = 0
	}
	flat := flattenLines(body)
	if len(flat) > bodySpace {
		flat = flat[:bodySpace]
	}
	top := (bodySpace - len(flat)) / 2
	if topAligned {
		top = 0
	}
	bottom := bodySpace - len(flat) - top
	blank := strings.Repeat(" ", width)
	for i := 0; i < top; i++ {
		lines = append(lines, blank)
	}
	for _, line := range flat {
		if strings.Contains(line, "\x1bP") {
			// Sixel graphics line: the DCS sequence paints the image where the
			// cursor currently is. Keep the frame's left padding so the columns
			// stay aligned, but add no trailing padding (that would draw spaces
			// over the image).
			lines = append(lines, strings.Repeat(" ", padX)+line)
			continue
		}
		if strings.Contains(line, imageReserveMarker) {
			// Rows covered by an inline image: the renderer writes nothing at
			// all for them, leaving the pixels untouched.
			lines = append(lines, line)
			continue
		}
		lines = append(lines, strings.Repeat(" ", padX)+padLine(line, inner)+strings.Repeat(" ", padX))
	}
	for i := 0; i < bottom; i++ {
		lines = append(lines, blank)
	}

	// Footer: rule + hint bar.
	lines = append(lines, rule)
	lines = append(lines, strings.Repeat(" ", padX)+
		padLine(hintStyle.Render(truncate(hint, inner)), inner)+strings.Repeat(" ", padX))

	// Never render more rows or wider rows than the terminal actually has.
	// Leave the last column empty: a few terminals advance one cell differently
	// for emoji/ambiguous-width characters, and an exact-width line that wraps
	// desynchronizes the whole frame.
	renderWidth := width
	if renderWidth > 1 {
		renderWidth--
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for i := range lines {
		lines[i] = padLine(lines[i], renderWidth)
	}
	for len(lines) < height {
		lines = append(lines, strings.Repeat(" ", renderWidth))
	}
	return strings.Join(lines, "\n")
}
