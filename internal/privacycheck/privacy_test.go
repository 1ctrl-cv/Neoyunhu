// Package privacycheck guards the repository against accidentally committing
// real personal data (phone numbers). Tests must only use the reserved example
// numbers below.
package privacycheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// allowedNumbers are reserved example/test numbers. Any other mobile number in
// the repository fails this test.
var allowedNumbers = map[string]bool{
	"13800000000": true,
	"13800001234": true,
}

var (
	// A run of eleven mobile digits, optionally grouped by spaces or dashes.
	separatedNumberPattern = regexp.MustCompile(`1[3-9][0-9](?:[ -]?[0-9]{4}){2}`)
	// Masked display form like 138****1234.
	maskedNumberPattern = regexp.MustCompile(`(1[3-9][0-9])\*{2,6}([0-9]{4})`)
	// allowedMasked holds the prefix (first 3 digits) and suffix (last 4) of
	// the reserved example numbers.
	allowedMasked = [][2]string{
		{"138", "0000"},
		{"138", "1234"},
	}
	textExtensions = map[string]bool{
		".go": true, ".md": true, ".txt": true, ".json": true,
		".ps1": true, ".sh": true, ".yml": true, ".yaml": true,
		".toml": true, ".mod": true, ".sum": true, ".xml": true,
		".proto": true, ".bat": true, ".cmd": true, ".html": true,
		".htm": true, ".env": true, ".log": true, ".mdx": true,
	}
	skipDirs = map[string]bool{
		".git": true, "vendor": true, "dist": true, "node_modules": true,
		".gocache": true, ".gopath": true, ".gomodcache": true, "_tools": true,
		"internal/tui/testdata/screens": true,
	}
)

// TestNoPersonalPhoneNumbers scans tracked text files for real-looking mobile
// numbers and only permits the reserved example numbers.
func TestNoPersonalPhoneNumbers(t *testing.T) {
	root := repoRoot(t)
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if rel != "." && skipDirs[rel] {
				return filepath.SkipDir
			}
			return nil
		}
		if !textExtensions[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		for _, violation := range findPhoneViolations(string(data)) {
			t.Errorf("%s contains a real-looking phone number (%s); use 13800000000 or 13800001234 in tests/docs", rel, violation)
		}
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk repository: %v", walkErr)
	}
}

// findPhoneViolations returns masked descriptions of phone-number-like values
// that are not reserved example numbers.
func findPhoneViolations(text string) []string {
	var violations []string
	for _, loc := range separatedNumberPattern.FindAllStringIndex(text, -1) {
		if !phoneBoundaryOK(text, loc[0], loc[1]) {
			continue
		}
		digits := keepDigits(text[loc[0]:loc[1]])
		if len(digits) != 11 {
			continue
		}
		if allowedNumbers[digits] {
			continue
		}
		violations = append(violations, maskNumber(digits))
	}
	for _, match := range maskedNumberPattern.FindAllStringSubmatch(text, -1) {
		allowed := false
		for _, pair := range allowedMasked {
			if match[1] == pair[0] && match[2] == pair[1] {
				allowed = true
				break
			}
		}
		if !allowed {
			violations = append(violations, maskNumber(match[1]+match[2]))
		}
	}
	return violations
}

// phoneBoundaryOK rejects matches that are part of a longer digit run, while
// still accepting an optional +86 country prefix.
func phoneBoundaryOK(text string, start, end int) bool {
	if start > 0 && isDigit(text[start-1]) {
		// Allow +8613800001234 / 8613800001234: the digits before the match
		// must be exactly the country code.
		before := text[:start]
		switch {
		case strings.HasSuffix(before, "+86"):
			before = before[:len(before)-3]
		case strings.HasSuffix(before, "86"):
			before = before[:len(before)-2]
		default:
			return false
		}
		if before != "" && isDigit(before[len(before)-1]) {
			return false
		}
	}
	if end < len(text) && isDigit(text[end]) {
		return false
	}
	return true
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func keepDigits(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); i++ {
		if isDigit(value[i]) {
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

// maskNumber keeps only enough digits to identify a violation without
// repeating the full number in the test output.
func maskNumber(number string) string {
	if len(number) < 7 {
		return number
	}
	return number[:3] + "****" + number[len(number)-4:]
}

// TestPhoneDetectionVariants checks the scanner itself without keeping a real
// number literal in the repository (pieces are assembled at runtime).
func TestPhoneDetectionVariants(t *testing.T) {
	realLooking := "139" + "1234" + "5678"
	cases := []string{
		"+86" + realLooking,
		"86" + realLooking,
		"139" + "-1234-" + "5678",
		"139" + " 1234 " + "5678",
		"139" + "****" + "5678",
	}
	for _, text := range cases {
		if got := findPhoneViolations(text); len(got) == 0 {
			t.Errorf("findPhoneViolations(%q) missed a phone number", text)
		}
	}
	for _, allowed := range []string{"13800000000", "138-0000-1234", "138****1234", "138****0000"} {
		if got := findPhoneViolations(allowed); len(got) != 0 {
			t.Errorf("findPhoneViolations(%q) = %v, want none", allowed, got)
		}
	}
	// Long numeric ids/timestamps must not be treated as phone numbers.
	for _, text := range []string{"1710000099000", "msg-1710000099000"} {
		if got := findPhoneViolations(text); len(got) != 0 {
			t.Errorf("findPhoneViolations(%q) = %v, want none", text, got)
		}
	}
}

// repoRoot returns the module root (the parent of internal/).
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source file")
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repository root not found at %s: %v", root, err)
	}
	return root
}
