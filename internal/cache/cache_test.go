package cache

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func useTempCache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	dirOverride = dir
	t.Cleanup(func() {
		// Background prunes scheduled by the test must finish before the
		// override is restored, otherwise they would observe a different
		// directory (and race with this write under -race).
		waitForAsyncPruneForTest()
		dirOverride = ""
	})
	return dir
}

func TestPathForURLIsSafeAndDeterministic(t *testing.T) {
	dir := useTempCache(t)

	first, err := PathForURL("https://example.com/media/photo.PNG?sign=1#x")
	if err != nil {
		t.Fatalf("PathForURL: %v", err)
	}
	second, err := PathForURL("https://example.com/media/photo.PNG?sign=1#x")
	if err != nil {
		t.Fatalf("PathForURL: %v", err)
	}
	if first != second {
		t.Fatalf("path is not deterministic: %q != %q", first, second)
	}
	if filepath.Dir(first) != dir {
		t.Fatalf("cache path = %q, dir should be %q", first, dir)
	}
	if !strings.HasSuffix(first, ".png") {
		t.Fatalf("path = %q, want .png suffix", first)
	}
	other, err := PathForURL("https://example.com/../../etc/passwd")
	if err != nil {
		t.Fatalf("PathForURL: %v", err)
	}
	if filepath.Dir(other) != dir {
		t.Fatalf("path traversal escaped cache dir: %q", other)
	}
}

func TestDownloadToCacheAndReuse(t *testing.T) {
	useTempCache(t)
	previous := allowPrivateHosts
	allowPrivateHosts = true
	t.Cleanup(func() { allowPrivateHosts = previous })

	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("image-bytes"))
	}))
	defer srv.Close()

	path, err := DownloadToCache(context.Background(), nil, srv.URL+"/a.png", false)
	if err != nil {
		t.Fatalf("DownloadToCache: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}
	if string(data) != "image-bytes" {
		t.Fatalf("cache content = %q", data)
	}

	again, err := DownloadToCache(context.Background(), nil, srv.URL+"/a.png", false)
	if err != nil {
		t.Fatalf("second DownloadToCache: %v", err)
	}
	if again != path {
		t.Fatalf("path = %q, want %q", again, path)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1 (second call must reuse cache)", got)
	}
}

func TestConcurrentDownloadsOfSameURL(t *testing.T) {
	useTempCache(t)
	previous := allowPrivateHosts
	allowPrivateHosts = true
	t.Cleanup(func() { allowPrivateHosts = previous })

	var requests atomic.Int32
	payload := strings.Repeat("x", 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		time.Sleep(20 * time.Millisecond)
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	const workers = 8
	var wg sync.WaitGroup
	paths := make([]string, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			paths[index], errs[index] = DownloadToCache(context.Background(), nil, srv.URL+"/same.png", false)
		}(i)
	}
	wg.Wait()

	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		if paths[i] != paths[0] {
			t.Fatalf("workers got different paths: %q vs %q", paths[i], paths[0])
		}
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatalf("read cache: %v", err)
	}
	if string(data) != payload {
		t.Fatalf("corrupted cache: got %d bytes", len(data))
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

func TestPruneRemovesOldFilesAndParts(t *testing.T) {
	dir := useTempCache(t)
	old := time.Now().Add(-48 * time.Hour)
	writeFile := func(name string, size int, mod time.Time) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
		return path
	}
	oldest := writeFile("old-cache.bin", 100, old)
	newest := writeFile("new-cache.bin", 100, time.Now())
	oldPart := writeFile("abandoned.part", 10, old)
	newPart := writeFile("recent.part", 10, time.Now())

	if err := Prune(150); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if _, err := os.Stat(oldest); !os.IsNotExist(err) {
		t.Fatalf("oldest cache file was not pruned: %v", err)
	}
	if _, err := os.Stat(newest); err != nil {
		t.Fatalf("newest cache file was pruned: %v", err)
	}
	if _, err := os.Stat(oldPart); !os.IsNotExist(err) {
		t.Fatalf("old .part file was not removed: %v", err)
	}
	if _, err := os.Stat(newPart); err != nil {
		t.Fatalf("recent .part file was removed: %v", err)
	}
}

// TestPruneAsyncSnapshotsDirectory ensures a background prune keeps using the
// cache directory that was active when it was scheduled. The race detector
// reported a race between Prune's Dir() read in the background goroutine and
// the t.Cleanup restore of the override; reading the override inside the
// goroutine could also make a test prune the real user cache.
func TestPruneAsyncSnapshotsDirectory(t *testing.T) {
	scheduled := t.TempDir()
	other := t.TempDir()
	dirOverride = scheduled
	defer func() {
		waitForAsyncPruneForTest()
		dirOverride = ""
	}()

	scheduledFile := filepath.Join(scheduled, "scheduled.bin")
	otherFile := filepath.Join(other, "other.bin")
	if err := os.WriteFile(scheduledFile, make([]byte, 64), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otherFile, make([]byte, 64), 0o600); err != nil {
		t.Fatal(err)
	}

	// Holding pruneMu keeps the background prune from resolving the directory
	// until after the override has been switched.
	pruneMu.Lock()
	PruneAsync(1)
	dirOverride = other
	pruneMu.Unlock()
	waitForAsyncPruneForTest()

	if _, err := os.Stat(scheduledFile); !os.IsNotExist(err) {
		t.Fatalf("PruneAsync did not prune its scheduled directory: %v", err)
	}
	if _, err := os.Stat(otherFile); err != nil {
		t.Fatalf("PruneAsync touched a directory it was not scheduled for: %v", err)
	}
}

func TestValidateMediaURL(t *testing.T) {
	if err := validateMediaURL("https://chat-img.jwznb.com/a.png"); err != nil {
		t.Fatalf("public URL rejected: %v", err)
	}
	if err := validateMediaURL("http://example.com/a.png"); err != nil {
		t.Fatalf("public http URL rejected: %v", err)
	}
	bad := []string{
		"ftp://example.com/a.png",
		"file:///etc/passwd",
		"http://localhost:8080/a",
		"http://127.0.0.1/a",
		"http://192.168.1.1/a",
		"http://[::1]/a",
		"http://169.254.169.254/latest/meta-data",
	}
	for _, raw := range bad {
		if err := validateMediaURL(raw); err == nil {
			t.Errorf("validateMediaURL(%q) accepted a local/private URL", raw)
		}
	}
}

func TestDownloadRejectsPrivateHost(t *testing.T) {
	useTempCache(t)
	if _, err := DownloadToCache(context.Background(), nil, "http://127.0.0.1:9/secret.png", false); err == nil {
		t.Fatal("loopback download was allowed")
	}
}
