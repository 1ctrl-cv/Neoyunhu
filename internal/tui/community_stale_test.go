package tui

import (
	"testing"

	"yhchat-tui/internal/api"
)

// TestStaleCommunityPostsIgnored verifies a late page for another community
// cannot replace the currently selected community's article list.
func TestStaleCommunityPostsIgnored(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.community.selectedBa = &api.Community{ID: 2}
	app.community.posts = []api.Post{{ID: 20, Title: "当前文章"}}
	app.community.loading = true

	app.Update(postsLoadedMsg{baID: 1, page: 1, posts: []api.Post{{ID: 10, Title: "旧分区文章"}}})
	if !app.community.loading {
		t.Fatal("stale posts response cleared loading state")
	}
	if len(app.community.posts) != 1 || app.community.posts[0].ID != 20 {
		t.Fatalf("stale posts replaced current list: %+v", app.community.posts)
	}
}

// TestStalePostDetailIgnored verifies an old article detail response cannot
// open an article the user no longer requested.
func TestStalePostDetailIgnored(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.community.view = communityListView
	app.community.requestedPostID = 2
	app.community.loading = true

	app.Update(postDetailMsg{postID: 1, detail: &api.PostDetail{Post: api.Post{ID: 1, Title: "旧文章"}}})
	if app.community.view != communityListView || app.community.postDetail != nil {
		t.Fatal("stale post detail was applied")
	}
	if !app.community.loading {
		t.Fatal("stale post detail cleared loading state")
	}
}

// TestStaleCommunityCommentsIgnored verifies comments for another article do
// not overwrite the article currently open.
func TestStaleCommunityCommentsIgnored(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.community.postDetail = &api.PostDetail{Post: api.Post{ID: 2}}
	app.community.postComments = []api.Comment{{ID: 20, Content: "当前评论"}}
	app.community.loading = true

	app.Update(commentsLoadedMsg{postID: 1, comments: []api.Comment{{ID: 10, Content: "旧评论"}}, total: 1})
	if !app.community.loading {
		t.Fatal("stale comments response cleared loading state")
	}
	if len(app.community.postComments) != 1 || app.community.postComments[0].ID != 20 {
		t.Fatalf("stale comments replaced current article: %+v", app.community.postComments)
	}
}

// TestStaleCommunityTabIgnored verifies a response for the previously selected
// tab cannot flip the tab bar back.
func TestStaleCommunityTabIgnored(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)

	app.community.tab = 1
	app.community.communities = []api.Community{{ID: 2, Name: "当前分区"}}
	app.community.loading = true

	app.Update(communitiesLoadedMsg{tab: 0, page: 1, communities: []api.Community{{ID: 1, Name: "旧分区"}}})
	if app.community.tab != 1 {
		t.Fatalf("tab = %d, want 1", app.community.tab)
	}
	if len(app.community.communities) != 1 || app.community.communities[0].ID != 2 {
		t.Fatalf("stale tab response replaced communities: %+v", app.community.communities)
	}
	if !app.community.loading {
		t.Fatal("stale tab response cleared loading state")
	}
}
