//go:build !windows

package tui

// DetectConsoleWidthMode reports the console cell-width mode. Non-Windows
// terminals render East Asian ambiguous characters as a single cell, which is
// what lipgloss assumes, so no compensation is needed.
func DetectConsoleWidthMode() ConsoleWidthMode {
	return ConsoleWidthMode{}
}
