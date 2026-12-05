// Package config persists neoyunhu settings (login token, device id and
// convenience preferences) in the user's home directory.
//
// The config file lives at:
//
//	~/.neoyunhu/config.json
//
// which maps to:
//   - Windows: %USERPROFILE%\.neoyunhu\config.json
//   - Linux/macOS: $HOME/.neoyunhu/config.json
//
// Legacy locations from older names (<home>/.neoyhchat, <home>/.yhchat-tui and
// their user config dir counterparts) are migrated automatically on first
// load. Set NEOYUNHU_CONFIG_DIR (or the older NEOYHCHAT_CONFIG_DIR /
// YHCHAT_CONFIG_DIR) to override the directory (useful for testing).
package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// AppName is used to build the config directory name and legacy paths.
const AppName = "neoyunhu"

// configDirName is the hidden directory created in the user's home directory.
const configDirName = ".neoyunhu"

// Legacy locations kept for migration from older project names. The newest
// entry is the intermediate Neoyhchat rename; the last is the original name.
var legacyConfigLocations = []struct {
	homeDir string
	appName string
}{
	{".neoyhchat", "neoyhchat"},
	{".yhchat-tui", "yhchat-tui"},
}

// configDirOverride returns the directory override from the environment.
// NEOYUNHU_CONFIG_DIR is current; the older NEOYHCHAT_CONFIG_DIR and
// YHCHAT_CONFIG_DIR names are still accepted.
func configDirOverride() string {
	for _, name := range []string{"NEOYUNHU_CONFIG_DIR", "NEOYHCHAT_CONFIG_DIR", "YHCHAT_CONFIG_DIR"} {
		if dir := os.Getenv(name); dir != "" {
			return dir
		}
	}
	return ""
}

// userHomeDir and userConfigDir are variables so tests can override them.
var (
	userHomeDir   = os.UserHomeDir
	userConfigDir = os.UserConfigDir
)

// Account is one saved login (token + display information).
type Account struct {
	Token       string `json:"token"`
	DeviceID    string `json:"deviceId,omitempty"`
	LoginMethod string `json:"loginMethod,omitempty"` // "email" or "sms"
	Email       string `json:"email,omitempty"`
	Name        string `json:"name,omitempty"`
	UserID      string `json:"userId,omitempty"`
}

// Image protocol preferences remembered from the first-run prompt.
const (
	// ImageProtocolText is the default: images are drawn with ANSI half blocks,
	// which works on every terminal.
	ImageProtocolText = "text"
	// ImageProtocolSixel draws images with the DEC sixel graphics protocol.
	// Only terminals that support sixel can display them.
	ImageProtocolSixel = "sixel"
)

// Config is the on-disk configuration.
type Config struct {
	Token    string `json:"token,omitempty"`
	DeviceID string `json:"deviceId,omitempty"`

	// ImageProtocol is "text" or "sixel"; empty means the first-run prompt has
	// not been answered yet.
	ImageProtocol string `json:"imageProtocol,omitempty"`

	// Preferences remembered between runs.
	LoginMethod string `json:"loginMethod,omitempty"` // "email" or "sms"
	LastEmail   string `json:"lastEmail,omitempty"`

	// Accounts holds every remembered login (multi-account support).
	Accounts []Account `json:"accounts,omitempty"`
}

// Store owns the config file location and its loaded contents.
type Store struct {
	Path string
	Data Config

	mu       sync.Mutex
	readOnly bool // the file could not be read; never overwrite it
}

// DefaultPath returns the config file path for the current user:
// ~/.neoyunhu/config.json.
func DefaultPath() (string, error) {
	if dir := configDirOverride(); dir != "" {
		return filepath.Join(dir, "config.json"), nil
	}
	home, err := userHomeDir()
	if err != nil {
		return "", fmt.Errorf("定位用户主目录失败: %w", err)
	}
	return filepath.Join(home, configDirName, "config.json"), nil
}

// legacyPaths returns the config locations used by older releases, newest
// first. An explicit config directory override disables legacy migration.
func legacyPaths() []string {
	if configDirOverride() != "" {
		return nil
	}
	var paths []string
	home, homeErr := userHomeDir()
	base, baseErr := userConfigDir()
	for _, location := range legacyConfigLocations {
		if homeErr == nil && home != "" {
			paths = append(paths, filepath.Join(home, location.homeDir, "config.json"))
		}
		if baseErr == nil && base != "" {
			paths = append(paths, filepath.Join(base, location.appName, "config.json"))
		}
	}
	return paths
}

// Load reads the config file. A missing file yields an empty config; a config
// found in the legacy location is migrated to the new home directory location.
// A corrupt file is moved aside (config.json.bad) and treated as empty, so the
// TUI can always start. The device id is generated on first use.
//
// A read failure other than "file does not exist" (locked file, ACL, transient
// I/O error) puts the store into read-only mode: the app can still run, but it
// never writes back and therefore cannot wipe an existing config.
func Load(path string) (*Store, error) {
	isDefaultLocation := path == ""
	if path == "" {
		var err error
		path, err = DefaultPath()
		if err != nil {
			return nil, err
		}
	} else if defaultPath, err := DefaultPath(); err == nil {
		isDefaultLocation = filepath.Clean(defaultPath) == filepath.Clean(path)
	}
	s := &Store{Path: path}
	var warn error

	raw, err := os.ReadFile(path)
	migrated := false
	legacyLoaded := false
	if errors.Is(err, os.ErrNotExist) && isDefaultLocation {
		// Migrate a legacy config location on first run after the rename. Only
		// the default location is migrated; a custom -config path must never
		// read or delete another location's secrets.
		for _, candidate := range legacyPaths() {
			if candidate == "" || candidate == path {
				continue
			}
			if legacyRaw, legacyErr := os.ReadFile(candidate); legacyErr == nil {
				raw = legacyRaw
				err = nil
				migrated = true
				legacyLoaded = true
				break
			}
		}
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		// first run
	case err != nil:
		// Permission/lock errors must not prevent the TUI from starting, but
		// they also must not lead to an immediate overwrite of the existing
		// (unreadable) file with an empty config.
		warn = fmt.Errorf("读取配置失败（本次以只读模式启动，不会覆盖配置文件）: %w", err)
		s.Data = Config{}
		s.readOnly = true
		err = nil
	default:
		if len(raw) > 0 {
			if jsErr := json.Unmarshal(raw, &s.Data); jsErr != nil {
				if backupErr := os.WriteFile(path+".bad", sanitizeConfigBackup(raw), 0o600); backupErr != nil {
					warn = fmt.Errorf("配置文件已损坏，且备份失败: %v（解析错误: %w）", backupErr, jsErr)
				} else {
					warn = fmt.Errorf("配置文件已损坏，已备份为 %s.bad: %w", path, jsErr)
				}
				s.Data = Config{}
			}
		}
	}

	// Phone numbers are never stored. If an older config still contains the
	// legacy lastMobile field (or a mobile field on a saved account), rewrite
	// the file so the value is purged from disk.
	if bytes.Contains(raw, []byte("lastMobile")) || bytes.Contains(raw, []byte(`"mobile"`)) {
		migrated = true
	}

	// Stable device id across restarts; also used by SMS login.
	if s.Data.DeviceID == "" {
		id, genErr := newDeviceID()
		if genErr != nil {
			return nil, genErr
		}
		s.Data.DeviceID = id
		migrated = true
	}
	if migrated && !s.readOnly {
		if saveErr := s.Save(); saveErr != nil {
			// The app can still run with the in-memory config; only
			// persistence is broken (e.g. read-only config directory).
			if warn == nil {
				warn = fmt.Errorf("配置无法保存到 %s: %w", path, saveErr)
			}
		} else if legacyLoaded {
			// The new location now holds the migrated data; remove the old
			// files so stale tokens/phone fields do not stay on disk.
			for _, oldPath := range legacyPaths() {
				if oldPath == "" || oldPath == path {
					continue
				}
				if _, statErr := os.Stat(oldPath); statErr != nil {
					continue
				}
				if removeErr := os.Remove(oldPath); removeErr != nil && warn == nil {
					warn = fmt.Errorf("旧配置已迁移，但删除 %s 失败: %w", oldPath, removeErr)
				}
			}
		}
	}
	return s, warn
}

// sanitizeConfigBackup removes legacy phone-number fields before the raw bytes
// of a corrupt config are kept as config.json.bad. Corrupt JSON falls back to a
// textual scrub so a phone number cannot be preserved by an unparseable file.
func sanitizeConfigBackup(raw []byte) []byte {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		delete(obj, "lastMobile")
		delete(obj, "mobile")
		if accountsRaw, ok := obj["accounts"]; ok {
			var accounts []map[string]json.RawMessage
			if aErr := json.Unmarshal(accountsRaw, &accounts); aErr == nil {
				for _, account := range accounts {
					delete(account, "mobile")
				}
				if cleaned, mErr := json.Marshal(accounts); mErr == nil {
					obj["accounts"] = cleaned
				}
			}
		}
		if cleaned, mErr := json.MarshalIndent(obj, "", "  "); mErr == nil {
			raw = cleaned
		}
	}
	raw = configPhoneFieldRe.ReplaceAll(raw, []byte("[redacted]"))
	raw = configFullPhoneRe.ReplaceAll(raw, []byte("[redacted]"))
	raw = configMaskedPhoneRe.ReplaceAll(raw, []byte("[redacted]"))
	return raw
}

var (
	configPhoneFieldRe  = regexp.MustCompile(`"(?:lastMobile|mobile)"\s*:\s*(?:"[^"]*"|[^,}\s]+)`)
	configFullPhoneRe   = regexp.MustCompile(`\b1[3-9][0-9]{9}\b`)
	configMaskedPhoneRe = regexp.MustCompile(`\b1[3-9][0-9]\*{4}[0-9]{4}\b`)
)

// Save atomically writes the config file (0600). The file is fsynced before
// the rename so a crash cannot leave a truncated config behind.
func (s *Store) Save() error {
	if s.Path == "" {
		return errors.New("config: empty path")
	}
	if s.readOnly {
		return errors.New("config: 配置以只读模式加载，未写入以避免覆盖原文件")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}
	raw, err := json.MarshalIndent(s.Data, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时配置文件失败: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("设置配置文件权限失败: %w", err)
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入配置失败: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("同步配置失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时配置文件失败: %w", err)
	}
	if err := os.Rename(tmpName, s.Path); err != nil {
		return fmt.Errorf("保存配置失败: %w", err)
	}
	cleanup = false
	return nil
}

// ClearToken removes the stored login token and saves the file.
func (s *Store) ClearToken() error {
	s.Data.Token = ""
	return s.Save()
}

// newDeviceID returns a random 32 hex-character device identifier accepted by
// the Yunhu API (it only requires a stable, custom string).
func newDeviceID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("生成设备 ID 失败: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// AccountList returns all remembered accounts, synthesizing one from the
// current token for configs written before multi-account support.
func (s *Store) AccountList() []Account {
	if s == nil {
		return nil
	}
	accounts := append([]Account(nil), s.Data.Accounts...)
	if s.Data.Token != "" {
		found := false
		for _, account := range accounts {
			if account.Token == s.Data.Token {
				found = true
				break
			}
		}
		if !found {
			accounts = append([]Account{{
				Token:       s.Data.Token,
				DeviceID:    s.Data.DeviceID,
				LoginMethod: s.Data.LoginMethod,
				Email:       s.Data.LastEmail,
			}}, accounts...)
		}
	}
	return accounts
}

// ActiveAccount returns the account matching the current token.
func (s *Store) ActiveAccount() (Account, bool) {
	if s == nil || s.Data.Token == "" {
		return Account{}, false
	}
	for _, account := range s.AccountList() {
		if account.Token == s.Data.Token {
			return account, true
		}
	}
	return Account{}, false
}

// UpsertAccount adds or updates an account entry.
func (s *Store) UpsertAccount(account Account) {
	if s == nil || account.Token == "" {
		return
	}
	if account.DeviceID == "" {
		account.DeviceID = s.Data.DeviceID
	}
	for i := range s.Data.Accounts {
		if s.Data.Accounts[i].Token == account.Token {
			s.Data.Accounts[i] = account
			return
		}
	}
	s.Data.Accounts = append(s.Data.Accounts, account)
}

// RemoveAccount drops one account entry.
func (s *Store) RemoveAccount(token string) {
	if s == nil || token == "" {
		return
	}
	kept := make([]Account, 0, len(s.Data.Accounts))
	for _, account := range s.Data.Accounts {
		if account.Token != token {
			kept = append(kept, account)
		}
	}
	s.Data.Accounts = kept
}

// SwitchAccount makes the given account the active one and updates the
// convenience fields (token, device id, remembered login method/email/mobile).
func (s *Store) SwitchAccount(token string) bool {
	if s == nil || token == "" {
		return false
	}
	for _, account := range s.AccountList() {
		if account.Token != token {
			continue
		}
		s.Data.Token = account.Token
		if account.DeviceID != "" {
			s.Data.DeviceID = account.DeviceID
		}
		s.Data.LoginMethod = account.LoginMethod
		s.Data.LastEmail = account.Email
		return true
	}
	return false
}
