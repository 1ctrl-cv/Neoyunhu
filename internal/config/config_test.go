package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCreatesDeviceIDAndSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.json")

	store, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if store.Data.DeviceID == "" {
		t.Fatal("expected generated device id")
	}
	if len(store.Data.DeviceID) != 32 {
		t.Fatalf("device id length = %d, want 32", len(store.Data.DeviceID))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config file not written: %v", err)
	}

	// The device id is stable across loads.
	again, err := Load(path)
	if err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if again.Data.DeviceID != store.Data.DeviceID {
		t.Fatalf("device id changed: %q != %q", again.Data.DeviceID, store.Data.DeviceID)
	}
}

func TestSaveAndClearToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	store, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	store.Data.Token = "token-123"
	store.Data.LoginMethod = "sms"
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if loaded.Data.Token != "token-123" || loaded.Data.LoginMethod != "sms" {
		t.Fatalf("unexpected reloaded config: %+v", loaded.Data)
	}

	if err := loaded.ClearToken(); err != nil {
		t.Fatalf("ClearToken: %v", err)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("reload after clear: %v", err)
	}
	if reloaded.Data.Token != "" {
		t.Fatalf("token not cleared: %q", reloaded.Data.Token)
	}
	if reloaded.Data.LoginMethod != "sms" {
		t.Fatalf("preferences lost after clearing token: %+v", reloaded.Data)
	}
}

func TestLoadCorruptConfigBacksUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := Load(path)
	if err == nil {
		t.Fatal("expected an error for corrupt config")
	}
	if store == nil {
		t.Fatal("expected a usable store alongside the warning")
	}
	if store.Data.DeviceID == "" {
		t.Fatal("expected device id to be regenerated")
	}
	backup, readErr := os.ReadFile(path + ".bad")
	if readErr != nil {
		t.Fatalf("backup not created: %v", readErr)
	}
	if string(backup) != "{not json" {
		t.Fatalf("backup content = %q", string(backup))
	}
}

func TestDefaultPathHonoursEnvOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NEOYUNHU_CONFIG_DIR", dir)
	path, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath: %v", err)
	}
	if path != filepath.Join(dir, "config.json") {
		t.Fatalf("path = %q, want %q", path, filepath.Join(dir, "config.json"))
	}
}

func TestLoadHonoursEnvOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NEOYUNHU_CONFIG_DIR", dir)
	store, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if store.Path != filepath.Join(dir, "config.json") {
		t.Fatalf("path = %q", store.Path)
	}
}

func TestSaveIsAtomicJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	store, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	store.Data.Token = "abc"
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Config
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("saved config is not valid JSON: %v", err)
	}
	if decoded.Token != "abc" || decoded.DeviceID == "" {
		t.Fatalf("unexpected saved config: %+v", decoded)
	}
	// No temp files left behind.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "config.json" {
			t.Fatalf("unexpected leftover file: %s", e.Name())
		}
	}
}

func TestDefaultPathUsesHomeDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("NEOYUNHU_CONFIG_DIR", "")
	previous := userHomeDir
	userHomeDir = func() (string, error) { return home, nil }
	t.Cleanup(func() { userHomeDir = previous })

	path, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath: %v", err)
	}
	want := filepath.Join(home, ".neoyunhu", "config.json")
	if path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
}

func TestLoadMigratesLegacyConfig(t *testing.T) {
	home := t.TempDir()
	legacyDir := t.TempDir()
	t.Setenv("NEOYUNHU_CONFIG_DIR", "")

	previousHome := userHomeDir
	previousConfig := userConfigDir
	userHomeDir = func() (string, error) { return home, nil }
	userConfigDir = func() (string, error) { return legacyDir, nil }
	t.Cleanup(func() {
		userHomeDir = previousHome
		userConfigDir = previousConfig
	})

	legacyPath := filepath.Join(legacyDir, "yhchat-tui", "config.json")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := Config{Token: "legacy-token", DeviceID: "legacy-device", LastEmail: "a@b.com"}
	raw, _ := json.Marshal(legacy)
	if err := os.WriteFile(legacyPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	wantPath := filepath.Join(home, ".neoyunhu", "config.json")
	if store.Path != wantPath {
		t.Fatalf("path = %q, want %q", store.Path, wantPath)
	}
	if store.Data.Token != "legacy-token" || store.Data.DeviceID != "legacy-device" || store.Data.LastEmail != "a@b.com" {
		t.Fatalf("legacy config not migrated: %+v", store.Data)
	}
	// The migrated file must exist at the new location.
	migrated, err := Load(wantPath)
	if err != nil {
		t.Fatalf("reload migrated: %v", err)
	}
	if migrated.Data.Token != "legacy-token" {
		t.Fatalf("migrated token = %q", migrated.Data.Token)
	}
	// The legacy file must be removed once the new one is safely written.
	if _, err := os.Stat(legacyPath); !os.IsNotExist(err) {
		t.Fatalf("legacy config still exists after migration: %v", err)
	}
}

// TestLoadMigratesOldHomeDirConfig covers upgrades from the previous project
// name, where the config lived in ~/.yhchat-tui instead of ~/.neoyunhu.
func TestLoadMigratesOldHomeDirConfig(t *testing.T) {
	home := t.TempDir()
	configRoot := t.TempDir()
	t.Setenv("NEOYUNHU_CONFIG_DIR", "")
	t.Setenv("YHCHAT_CONFIG_DIR", "")

	previousHome := userHomeDir
	previousConfig := userConfigDir
	userHomeDir = func() (string, error) { return home, nil }
	userConfigDir = func() (string, error) { return configRoot, nil }
	t.Cleanup(func() {
		userHomeDir = previousHome
		userConfigDir = previousConfig
	})

	oldPath := filepath.Join(home, ".yhchat-tui", "config.json")
	if err := os.MkdirAll(filepath.Dir(oldPath), 0o700); err != nil {
		t.Fatal(err)
	}
	oldConfig := Config{Token: "old-token", DeviceID: "old-device"}
	raw, _ := json.Marshal(oldConfig)
	if err := os.WriteFile(oldPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	wantPath := filepath.Join(home, configDirName, "config.json")
	if store.Path != wantPath {
		t.Fatalf("path = %q, want %q", store.Path, wantPath)
	}
	if store.Data.Token != "old-token" || store.Data.DeviceID != "old-device" {
		t.Fatalf("old home config not migrated: %+v", store.Data)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("old home config still exists: %v", err)
	}
}

// TestLoadMigratesIntermediateConfig covers the short-lived Neoyhchat build:
// its config lived in ~/.neoyhchat before the final Neoyunhu rename.
func TestLoadMigratesIntermediateConfig(t *testing.T) {
	home := t.TempDir()
	configRoot := t.TempDir()
	t.Setenv("NEOYUNHU_CONFIG_DIR", "")
	t.Setenv("NEOYHCHAT_CONFIG_DIR", "")
	t.Setenv("YHCHAT_CONFIG_DIR", "")

	previousHome := userHomeDir
	previousConfig := userConfigDir
	userHomeDir = func() (string, error) { return home, nil }
	userConfigDir = func() (string, error) { return configRoot, nil }
	t.Cleanup(func() {
		userHomeDir = previousHome
		userConfigDir = previousConfig
	})

	intermediatePath := filepath.Join(home, ".neoyhchat", "config.json")
	if err := os.MkdirAll(filepath.Dir(intermediatePath), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(Config{Token: "intermediate-token", DeviceID: "intermediate-device"})
	if err := os.WriteFile(intermediatePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if store.Data.Token != "intermediate-token" || store.Data.DeviceID != "intermediate-device" {
		t.Fatalf("intermediate config not migrated: %+v", store.Data)
	}
	if _, err := os.Stat(intermediatePath); !os.IsNotExist(err) {
		t.Fatalf("intermediate config still exists: %v", err)
	}
}

// TestDefaultPathHonoursLegacyEnvOverride keeps existing shell setups working
// after the environment variable rename.
func TestDefaultPathHonoursLegacyEnvOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NEOYUNHU_CONFIG_DIR", "")
	t.Setenv("YHCHAT_CONFIG_DIR", dir)
	path, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath: %v", err)
	}
	if path != filepath.Join(dir, "config.json") {
		t.Fatalf("path = %q, want %q", path, filepath.Join(dir, "config.json"))
	}
}

// TestDefaultPathHonoursIntermediateEnvOverride keeps the short-lived
// NEOYHCHAT_CONFIG_DIR name working for shells configured during the rename.
func TestDefaultPathHonoursIntermediateEnvOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NEOYUNHU_CONFIG_DIR", "")
	t.Setenv("NEOYHCHAT_CONFIG_DIR", dir)
	t.Setenv("YHCHAT_CONFIG_DIR", "")
	path, err := DefaultPath()
	if err != nil {
		t.Fatalf("DefaultPath: %v", err)
	}
	if path != filepath.Join(dir, "config.json") {
		t.Fatalf("path = %q, want %q", path, filepath.Join(dir, "config.json"))
	}
}

// TestLoadCustomPathDoesNotMigrateLegacy ensures a custom -config path never
// reads or removes secrets from the legacy/default location.
func TestLoadCustomPathDoesNotMigrateLegacy(t *testing.T) {
	home := t.TempDir()
	legacyDir := t.TempDir()
	t.Setenv("NEOYUNHU_CONFIG_DIR", "")
	previousHome := userHomeDir
	previousConfig := userConfigDir
	userHomeDir = func() (string, error) { return home, nil }
	userConfigDir = func() (string, error) { return legacyDir, nil }
	t.Cleanup(func() {
		userHomeDir = previousHome
		userConfigDir = previousConfig
	})

	legacyPath := filepath.Join(legacyDir, "yhchat-tui", "config.json")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, []byte(`{"token":"legacy-token"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	custom := filepath.Join(t.TempDir(), "custom.json")
	store, err := Load(custom)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if store.Data.Token != "" {
		t.Fatalf("custom path inherited legacy token %q", store.Data.Token)
	}
	if _, statErr := os.Stat(legacyPath); statErr != nil {
		t.Fatalf("legacy config was touched by a custom path load: %v", statErr)
	}
}

// TestLoadReadFailureDoesNotOverwrite verifies that an unreadable config is not
// replaced by an empty one (which used to silently drop the stored token).
func TestLoadReadFailureDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := Load(path)
	if err == nil {
		t.Fatal("expected a warning for an unreadable config path")
	}
	if store == nil {
		t.Fatal("expected a usable store alongside the warning")
	}
	if store.Data.DeviceID == "" {
		t.Fatal("expected an in-memory device id")
	}
	if saveErr := store.Save(); saveErr == nil {
		t.Fatal("Save must refuse to overwrite an unreadable config")
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	for _, entry := range entries {
		if entry.Name() != "config.json" {
			t.Fatalf("unexpected file next to config path: %s", entry.Name())
		}
	}
}

// TestCorruptBackupScrubsPhone ensures config.json.bad cannot preserve a phone
// number from an old, corrupted config.
func TestCorruptBackupScrubsPhone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"token":"tok","lastMobile":"13800001234",`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected a warning for corrupt config")
	}
	backup, err := os.ReadFile(path + ".bad")
	if err != nil {
		t.Fatalf("backup not created: %v", err)
	}
	if strings.Contains(string(backup), "13800001234") {
		t.Fatalf("backup still contains a phone number: %s", backup)
	}
	if strings.Contains(string(backup), "lastMobile") {
		t.Fatalf("backup still contains the phone field: %s", backup)
	}
}

func TestLoadPurgesRememberedMobile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	raw := []byte(`{"token":"tok","deviceId":"dev-1","lastMobile":"138****1234",` +
		`"accounts":[{"token":"tok","mobile":"138****1234"}]}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if store.Data.Token != "tok" {
		t.Fatalf("token = %q", store.Data.Token)
	}
	// Loading a legacy config must remove the phone fields from disk.
	persisted, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read persisted config: %v", err)
	}
	if strings.Contains(string(persisted), "lastMobile") || strings.Contains(string(persisted), `"mobile"`) {
		t.Fatalf("persisted config still contains phone fields: %s", persisted)
	}
}
