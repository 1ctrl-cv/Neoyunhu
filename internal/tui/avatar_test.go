package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// TestProfileEditAvatarURL verifies the URL field is sent to edit-avatar and
// the profile card is updated only after the request succeeds.
func TestProfileEditAvatarURL(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openHomeScreen(t, app)

	cmd := sendKey(t, app, tea.KeyEnter)
	applyAll(t, app, cmd)
	if app.home.detail != detailFormAvatar {
		t.Fatalf("detail = %v, want avatar form", app.home.detail)
	}
	if len(app.home.fields) != 2 {
		t.Fatalf("avatar form fields = %d, want 2", len(app.home.fields))
	}

	// An invalid URL must not optimistically change the stored avatar.
	before := app.home.user.Data.AvatarURL
	app.home.fields[1].SetValue("ftp://example.com/a.png")
	got, submitCmd := app.home.submitForm()
	app.home = got
	if submitCmd != nil {
		t.Fatal("invalid avatar URL should not send a request")
	}
	if !strings.Contains(app.home.errText, "http") {
		t.Fatalf("invalid URL error = %q", app.home.errText)
	}
	if app.home.user.Data.AvatarURL != before {
		t.Fatal("invalid avatar URL changed the profile card")
	}

	url := "https://example.com/new-avatar.png"
	app.home.fields[1].SetValue(url)
	cmd = sendKey(t, app, tea.KeyEnter)
	msg := waitFor[profileActionDoneMsg](t, cmd)
	if msg.err != nil {
		t.Fatalf("edit avatar: %v", msg.err)
	}
	app.Update(msg)

	if ts.editedAvatar != url {
		t.Fatalf("edited avatar = %q, want %q", ts.editedAvatar, url)
	}
	if app.home.user.Data.AvatarURL != url {
		t.Fatalf("profile avatar = %q, want %q", app.home.user.Data.AvatarURL, url)
	}
	if !strings.Contains(app.View(), "头像已更新") {
		t.Fatalf("success message missing\n%s", app.View())
	}
}

// TestProfileEditAvatarLocalPath verifies local paths are routed to the upload
// flow (the API upload itself is covered by internal/api tests).
func TestProfileEditAvatarLocalPath(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openHomeScreen(t, app)
	cmd := sendKey(t, app, tea.KeyEnter)
	applyAll(t, app, cmd)

	// Missing local file: stay in the form with a clear error.
	app.home.fields[0].SetValue(filepath.Join(t.TempDir(), "missing.png"))
	got, submitCmd := app.home.submitForm()
	app.home = got
	if submitCmd != nil {
		t.Fatal("missing local image should not start an upload")
	}
	if !strings.Contains(app.home.errText, "本地图片不存在") {
		t.Fatalf("missing-file error = %q", app.home.errText)
	}

	// Both fields filled: refuse instead of silently preferring one.
	path := filepath.Join(t.TempDir(), "avatar.png")
	if err := os.WriteFile(path, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	app.home.fields[0].SetValue(path)
	app.home.fields[1].SetValue("https://example.com/a.png")
	got, submitCmd = app.home.submitForm()
	app.home = got
	if submitCmd != nil {
		t.Fatal("both avatar sources should not start a request")
	}
	if !strings.Contains(app.home.errText, "只能填写一个") {
		t.Fatalf("both-sources error = %q", app.home.errText)
	}

	// A valid local path schedules the upload command.
	app.home.fields[1].SetValue("")
	localCmd := sendKey(t, app, tea.KeyEnter)
	if localCmd == nil {
		t.Fatal("local avatar path did not schedule an upload")
	}
	if !app.home.loading {
		t.Fatal("upload did not enter loading state")
	}
	if app.home.errText != "" {
		t.Fatalf("unexpected error: %q", app.home.errText)
	}
}

// TestAvatarFormShowsBothSources guards the visible UI: local path and URL
// must both be discoverable without guessing.
func TestAvatarFormShowsBothSources(t *testing.T) {
	ts := newTestServer(t)
	app, _ := newTestApp(t, ts)
	loginEmail(t, app)
	openHomeScreen(t, app)
	cmd := sendKey(t, app, tea.KeyEnter)
	applyAll(t, app, cmd)

	view := app.View()
	for _, want := range []string{"本地图片路径", "图片 URL", "上传到官方图片服务器"} {
		if !strings.Contains(view, want) {
			t.Errorf("avatar form missing %q\n%s", want, view)
		}
	}
}
