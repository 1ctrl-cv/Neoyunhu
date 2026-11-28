//go:build windows

package tui

import (
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// DetectConsoleWidthMode probes the attached console and reports how it measures
// East Asian ambiguous characters and box drawing characters.
//
// The classic Windows Console Host (conhost.exe) with a CJK font draws most
// ambiguous characters as two cells while lipgloss assumes one; Windows
// Terminal and the usual Unix terminals use one. A frame measured with the
// wrong assumption overflows by one cell per ambiguous character, wraps and
// scrolls the alternate screen, which desynchronizes the renderer.
//
// The probe writes a few characters on the current line, reads the cursor
// advance and restores the cursor; the Bubble Tea program clears the screen
// right afterwards, so nothing leaks to the UI.
func DetectConsoleWidthMode() ConsoleWidthMode {
	handle := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return ConsoleWidthMode{}
	}
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(handle, &info); err != nil {
		return ConsoleWidthMode{}
	}
	if err := windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.ENABLE_PROCESSED_OUTPUT); err != nil {
		return ConsoleWidthMode{}
	}
	defer func() { _ = windows.SetConsoleMode(handle, mode) }()

	x0 := int(info.CursorPosition.X)
	y0 := int(info.CursorPosition.Y)
	line := int(info.CursorPosition.Y)

	// 3 cells if narrow, 6 cells if double width.
	ambiguousWide := measureConsoleAdvance(handle, x0, y0, line, "···") > 3
	boxWide := measureConsoleAdvance(handle, x0, y0, line, "───") > 3

	// Clear what the probe wrote and restore the cursor.
	_ = windows.SetConsoleCursorPosition(handle, windows.Coord{X: 0, Y: int16(line)})
	_, _ = os.Stdout.WriteString(strings.Repeat(" ", 8))
	_ = windows.SetConsoleCursorPosition(handle, windows.Coord{X: int16(x0), Y: int16(y0)})

	return ConsoleWidthMode{AmbiguousWide: ambiguousWide, BoxWide: boxWide}
}

// measureConsoleAdvance writes probe at column 0 of line and returns the cursor
// column it advanced to, then restores the cursor.
func measureConsoleAdvance(handle windows.Handle, x0, y0, line int, probe string) int {
	if err := windows.SetConsoleCursorPosition(handle, windows.Coord{X: 0, Y: int16(line)}); err != nil {
		return 3
	}
	_, _ = os.Stdout.WriteString(probe)
	var after windows.ConsoleScreenBufferInfo
	advance := 3
	if err := windows.GetConsoleScreenBufferInfo(handle, &after); err == nil {
		advance = int(after.CursorPosition.X)
	}
	_ = windows.SetConsoleCursorPosition(handle, windows.Coord{X: int16(x0), Y: int16(y0)})
	return advance
}
