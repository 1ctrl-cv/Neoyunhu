// Package cache stores downloaded media (images/videos/avatars) under
// ~/.neoyunhu/cache so repeated views do not re-download the same file.
package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	dirName     = ".neoyunhu"
	cacheDir    = "cache"
	maxImage    = 30 << 20  // 30 MiB
	maxVideo    = 200 << 20 // 200 MiB
	httpTimeout = 60 * time.Second

	// DefaultMaxBytes is the total cache budget; Prune deletes the oldest
	// files when the cache grows beyond it.
	DefaultMaxBytes = 512 << 20 // 512 MiB
	// partMaxAge is how long an abandoned .part temp file is kept.
	partMaxAge = time.Hour
)

// dirOverride is set by tests so they never touch the real user cache.
var dirOverride string

// allowPrivateHosts lets tests download from httptest servers. Production
// downloads must not be driven to loopback/private addresses by message data.
var allowPrivateHosts bool

// pruneMu serializes Prune calls (it can run from several download goroutines).
var pruneMu sync.Mutex

// Dir returns the cache directory (~/.neoyunhu/cache).
func Dir() string {
	if dirOverride != "" {
		return dirOverride
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, dirName, cacheDir)
}

// EnsureDir creates the cache directory if it does not exist.
func EnsureDir() (string, error) {
	dir := Dir()
	if dir == "" {
		return "", errors.New("无法定位用户主目录")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("创建缓存目录失败: %w", err)
	}
	return dir, nil
}

// PathForURL returns the deterministic cache path for a remote media URL.
func PathForURL(rawURL string) (string, error) {
	dir, err := EnsureDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(rawURL))
	name := hex.EncodeToString(sum[:])[:24] + extension(rawURL)
	return filepath.Join(dir, name), nil
}

// extension keeps a short, safe suffix from the URL path.
func extension(rawURL string) string {
	clean := rawURL
	if i := strings.IndexAny(clean, "?#"); i >= 0 {
		clean = clean[:i]
	}
	ext := strings.ToLower(filepath.Ext(clean))
	if len(ext) < 2 || len(ext) > 8 {
		return ".bin"
	}
	for _, r := range ext[1:] {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ".bin"
		}
	}
	return ext
}

// Exists reports whether the media for rawURL is already cached.
func Exists(rawURL string) (string, bool) {
	path, err := PathForURL(rawURL)
	if err != nil {
		return "", false
	}
	if info, statErr := os.Stat(path); statErr == nil && info.Size() > 0 {
		return path, true
	}
	return path, false
}

// downloadLocks serializes concurrent downloads of the same cache path within
// this process; the lock is released once the file is complete.
var downloadLocks sync.Map // map[string]*sync.Mutex

func lockFor(path string) *sync.Mutex {
	value, _ := downloadLocks.LoadOrStore(path, &sync.Mutex{})
	return value.(*sync.Mutex)
}

// DownloadToCache downloads a media URL into the cache and returns the local
// path. Existing files are returned without downloading again. The content is
// written atomically; oversized responses are rejected. Concurrent requests
// for the same URL are serialized and only one download is performed.
func DownloadToCache(ctx context.Context, client *http.Client, rawURL string, video bool) (string, error) {
	if strings.TrimSpace(rawURL) == "" {
		return "", errors.New("媒体 URL 为空")
	}
	if err := validateMediaURL(rawURL); err != nil {
		return "", err
	}
	path, err := PathForURL(rawURL)
	if err != nil {
		return "", err
	}
	lock := lockFor(path)
	lock.Lock()
	defer lock.Unlock()

	if info, statErr := os.Stat(path); statErr == nil && info.Size() > 0 {
		return path, nil
	}
	if client == nil {
		client = &http.Client{Timeout: httpTimeout}
	}
	client = secureHTTPClient(client)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", fmt.Errorf("创建下载请求失败: %w", err)
	}
	applyMediaHeaders(req)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载媒体失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载媒体失败: HTTP %d", resp.StatusCode)
	}
	limit := int64(maxImage)
	if video {
		limit = maxVideo
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".media-*.part")
	if err != nil {
		return "", fmt.Errorf("创建缓存文件失败: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	n, copyErr := io.Copy(tmp, io.LimitReader(resp.Body, limit+1))
	closeErr := tmp.Close()
	if copyErr != nil {
		return "", fmt.Errorf("下载媒体失败: %w", copyErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("写入缓存失败: %w", closeErr)
	}
	if n > limit {
		return "", fmt.Errorf("媒体文件超过缓存上限（%d MB）", limit>>20)
	}
	if _, err := os.Stat(path); err == nil {
		// Another process finished the same download while this one ran.
		return path, nil
	}
	if err := os.Rename(tmpPath, path); err != nil {
		if info, statErr := os.Stat(path); statErr == nil && info.Size() > 0 {
			return path, nil
		}
		return "", fmt.Errorf("保存缓存失败: %w", err)
	}
	cleanup = false
	PruneAsync(DefaultMaxBytes)
	return path, nil
}

// applyMediaHeaders sets the headers the Yunhu media CDN expects. Without a
// browser Referer chat-img.jwznb.com answers 403 (the official web client sends
// one), so media downloads must look like requests from the web client.
func applyMediaHeaders(req *http.Request) {
	req.Header.Set("User-Agent", "Neoyunhu/0.2")
	if mediaHostNeedsReferer(req.URL.Hostname()) {
		req.Header.Set("Referer", "https://chat.yhchat.com/")
	}
}

// mediaHostNeedsReferer reports whether a media host is one of the Yunhu CDN
// hosts that reject requests without a Referer.
func mediaHostNeedsReferer(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, suffix := range []string{"jwznb.com", "yhchat.com", "jwzhd.com"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

// secureHTTPClient clones client so redirects are validated against the same
// URL policy as the initial request.
func secureHTTPClient(client *http.Client) *http.Client {
	clone := *client
	previous := client.CheckRedirect
	clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := validateMediaURL(req.URL.String()); err != nil {
			return err
		}
		if previous != nil {
			return previous(req, via)
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}
	return &clone
}

// validateMediaURL rejects non-HTTP(S) URLs and URLs whose host is obviously
// local/private. Message content is attacker-controlled, so the cache must not
// be usable to probe local services.
func validateMediaURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("媒体 URL 无效: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("不支持的媒体 URL 协议: %s", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return errors.New("媒体 URL 缺少主机名")
	}
	if allowPrivateHosts {
		return nil
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return errors.New("拒绝从本地主机下载媒体")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return errors.New("拒绝从内网/本机地址下载媒体")
		}
	}
	return nil
}

// PruneAsync runs Prune in the background; failures are ignored because cache
// cleanup must never break a download.
//
// The directory is resolved on the calling goroutine before the goroutine
// starts: background work must not read the mutable cache-dir override after
// the caller returns. Tests swap that override and restore it in t.Cleanup, and
// the background goroutine racing with the restore was reported by the race
// detector (and could even prune the real user cache instead of the temp dir).
func PruneAsync(maxBytes int64) {
	dir := Dir()
	pruneWaitGroup.Add(1)
	go func() {
		defer pruneWaitGroup.Done()
		_ = pruneDir(dir, maxBytes)
	}()
}

// pruneWaitGroup tracks in-flight background prunes so tests can wait for them
// before restoring the cache directory override.
var pruneWaitGroup sync.WaitGroup

// waitForAsyncPruneForTest blocks until all scheduled background prunes have
// finished.
func waitForAsyncPruneForTest() {
	pruneWaitGroup.Wait()
}

// Prune removes abandoned temp files and trims the cache to maxBytes by
// deleting the least recently modified files first.
func Prune(maxBytes int64) error {
	return pruneDir(Dir(), maxBytes)
}

// pruneDir is Prune with the target directory resolved by the caller.
func pruneDir(dir string, maxBytes int64) error {
	pruneMu.Lock()
	defer pruneMu.Unlock()
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if dir == "" {
		return errors.New("无法定位用户主目录")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	type cacheEntry struct {
		path    string
		size    int64
		modTime time.Time
	}
	var files []cacheEntry
	var total int64
	now := time.Now()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue
		}
		full := filepath.Join(dir, entry.Name())
		if strings.HasSuffix(entry.Name(), ".part") {
			if now.Sub(info.ModTime()) > partMaxAge {
				_ = os.Remove(full)
			}
			continue
		}
		files = append(files, cacheEntry{path: full, size: info.Size(), modTime: info.ModTime()})
		total += info.Size()
	}
	if total <= maxBytes {
		return nil
	}
	sort.Slice(files, func(i, j int) bool { return files[i].modTime.Before(files[j].modTime) })
	for _, file := range files {
		if total <= maxBytes {
			break
		}
		if err := os.Remove(file.path); err == nil {
			total -= file.size
		}
	}
	return nil
}
