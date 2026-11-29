package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestDevBaseVersionMatchesTUI keeps the development version shown by local
// builds (tools/build fallback) in sync with the value compiled into the
// application. After a release both must be bumped together.
func TestDevBaseVersionMatchesTUI(t *testing.T) {
	path := filepath.Join("..", "..", "internal", "tui", "version.go")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	match := regexp.MustCompile(`(?m)^\s*Version\s*=\s*"([^"]+)"`).FindSubmatch(raw)
	if match == nil {
		t.Fatalf("no Version assignment found in %s", path)
	}
	if got := string(match[1]); got != devBaseVersion {
		t.Fatalf("internal/tui/version.go Version = %q, want %q (update both together)", got, devBaseVersion)
	}
}

// TestIsVersionTag ensures only real version tags are used as the build
// version. An abbreviated commit hash such as "989c67a" starts with a digit and
// must not be mistaken for a version.
func TestIsVersionTag(t *testing.T) {
	versions := []string{"1.2.3", "v1.2.3", "0.1.0-dev", "v2.0.0-rc.1", "1.2.3-dirty", "v1.2.3-5-gabc1234"}
	for _, s := range versions {
		if !isVersionTag(s) {
			t.Errorf("isVersionTag(%q) = false, want true", s)
		}
	}
	notVersions := []string{"", "v", "989c67a", "abc1234", "dev-989c67a", "v1", "release"}
	for _, s := range notVersions {
		if isVersionTag(s) {
			t.Errorf("isVersionTag(%q) = true, want false", s)
		}
	}
}

// TestValidateOutDirRejectsUnsafePaths verifies that -out cannot point at the
// repository root, an ancestor, a filesystem root or .git.
func TestValidateOutDirRejectsUnsafePaths(t *testing.T) {
	root := t.TempDir()
	repoRoot := filepath.Join(root, "repo")
	if err := os.MkdirAll(repoRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := validateOutDir(filepath.Join(repoRoot, "dist"), repoRoot); err != nil {
		t.Fatalf("dist/ should be accepted: %v", err)
	}
	if err := validateOutDir(filepath.Join(root, "custom-out"), repoRoot); err != nil {
		t.Fatalf("sibling directory should be accepted: %v", err)
	}

	bad := map[string]string{
		"repo root":  repoRoot,
		"parent dir": root,
		"empty":      "",
		"dot":        ".",
		"git dir":    filepath.Join(repoRoot, ".git"),
		"filesystem": filepath.VolumeName(repoRoot) + string(filepath.Separator),
	}
	for name, dir := range bad {
		if err := validateOutDir(dir, repoRoot); err == nil {
			t.Errorf("validateOutDir(%s=%q) accepted an unsafe path", name, dir)
		}
	}
}

// TestPrepareOutDirKeepsUnknownFiles ensures cleaning only touches build
// artifacts and never deletes user files.
func TestPrepareOutDirKeepsUnknownFiles(t *testing.T) {
	dir := t.TempDir()
	artifacts := []string{
		"neoyunhu-windows-amd64.exe",
		"neoyunhu-linux-amd64",
	}
	for _, name := range artifacts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old build"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keepFile := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(keepFile, []byte("important"), 0o644); err != nil {
		t.Fatal(err)
	}
	keepDir := filepath.Join(dir, "keep")
	if err := os.Mkdir(keepDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := prepareOutDir(dir, false); err != nil {
		t.Fatalf("prepareOutDir: %v", err)
	}

	for _, name := range artifacts {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("artifact %s was not removed", name)
		}
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Errorf("unknown file was removed: %v", err)
	}
	if _, err := os.Stat(keepDir); err != nil {
		t.Errorf("unknown directory was removed: %v", err)
	}
}

// TestPrepareOutDirNoClean verifies -no-clean leaves old artifacts in place.
func TestPrepareOutDirNoClean(t *testing.T) {
	dir := t.TempDir()
	artifact := filepath.Join(dir, "neoyunhu-linux-amd64")
	if err := os.WriteFile(artifact, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := prepareOutDir(dir, true); err != nil {
		t.Fatalf("prepareOutDir: %v", err)
	}
	if _, err := os.Stat(artifact); err != nil {
		t.Fatalf("-no-clean removed an artifact: %v", err)
	}
}
