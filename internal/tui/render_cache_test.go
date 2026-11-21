package tui

import (
	"testing"

	"github.com/charmbracelet/bubbles/spinner"

	"yhchat-tui/internal/api"
)

// TestMessageRenderCachePersists verifies the cache shared by model copies is
// actually warm after a View call (it used to be written into a discarded copy).
func TestMessageRenderCachePersists(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.invalidateMessageLines()
	_ = app.View()
	if app.chat.renderCache == nil || len(app.chat.renderCache.lines) == 0 {
		t.Fatal("message render cache was not populated by View")
	}
	if len(app.chat.renderCache.starts) == 0 {
		t.Fatal("message start offsets were not cached")
	}
}

// TestArticleMarkdownCache verifies article rendering is cached between frames.
func TestArticleMarkdownCache(t *testing.T) {
	m := newCommunityModel(nil, "")
	m.width, m.height = 100, 32
	m.postDetail = &api.PostDetail{Post: api.Post{ID: 1, Title: "标题", Content: "# 标题\n\n正文"}}
	m.articleCache = &articleMarkdownCache{}
	first, _ := m.buildArticleLines()
	if m.articleCache.lines == nil {
		t.Fatal("article markdown cache was not populated")
	}
	cached := m.articleCache.lines
	second, _ := m.buildArticleLines()
	if len(first) != len(second) {
		t.Fatalf("cached render changed line count: %d vs %d", len(first), len(second))
	}
	if &m.articleCache.lines[0] != &cached[0] {
		t.Fatal("article markdown was re-rendered instead of using the cache")
	}
}

// TestSpinnerStopsWhenIdle verifies the spinner only reschedules while busy.
func TestSpinnerStopsWhenIdle(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.chat.loadingMessages = false
	app.chat.loadingConversations = false
	app.chat.loadingOlder = false
	app.chat.sending = false
	app.chat.overlayLoading = false
	if _, cmd := app.chat.Update(spinner.TickMsg{}); cmd != nil {
		t.Fatal("idle chat spinner kept rescheduling")
	}

	app.chat.loadingMessages = true
	if _, cmd := app.chat.Update(spinner.TickMsg{}); cmd == nil {
		t.Fatal("busy chat spinner did not reschedule")
	}
}
