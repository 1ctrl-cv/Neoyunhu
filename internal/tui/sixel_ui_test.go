package tui

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"neoyunhu/internal/api"
	"neoyunhu/internal/config"
)

// TestFirstRunImageProtocolPrompt checks that a fresh config asks the user to
// choose between plain text and sixel rendering, and stores the answer.
func TestFirstRunImageProtocolPrompt(t *testing.T) {
	store := &config.Store{
		Path: filepath.Join(t.TempDir(), "config.json"),
		Data: config.Config{DeviceID: "test-device"},
	}
	app := New(api.New("test-device"), store)
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 32})

	if cmd := app.Init(); cmd != nil {
		t.Fatal("first-run prompt should not start any commands")
	}
	if app.screen != screenFirstRun {
		t.Fatalf("screen = %v, want first run", app.screen)
	}
	view := app.View()
	for _, want := range []string{"首次启动", "纯文本", "Sixel"} {
		if !strings.Contains(view, want) {
			t.Errorf("first-run view missing %q:\n%s", want, view)
		}
	}

	sendKey(t, app, tea.KeyRight)
	sendKey(t, app, tea.KeyEnter)
	if app.screen != screenLogin {
		t.Fatalf("screen after choosing = %v, want login", app.screen)
	}
	if store.Data.ImageProtocol != config.ImageProtocolSixel {
		t.Fatalf("saved protocol = %q", store.Data.ImageProtocol)
	}
	if app.login.imageProtocol != config.ImageProtocolSixel {
		t.Fatalf("login protocol = %q", app.login.imageProtocol)
	}
	raw, err := os.ReadFile(store.Path)
	if err != nil {
		t.Fatalf("read saved config: %v", err)
	}
	if !strings.Contains(string(raw), `"imageProtocol": "sixel"`) &&
		!strings.Contains(string(raw), `"imageProtocol":"sixel"`) {
		t.Fatalf("config does not persist the choice:\n%s", raw)
	}
}

// TestScreenChromeKeepsSixelLine checks the layout does not pad over or split a
// sixel DCS sequence (padding would be printed on top of the image).
func TestScreenChromeKeepsSixelLine(t *testing.T) {
	seq := "\x1bPq\"1;1;4;4#215;2;100;100;100#215!4~$-\x1b\\"
	out := screenChrome(40, 10, "left", "right", []string{seq, "", ""}, "hint")
	if !strings.Contains(out, seq) {
		t.Fatalf("sixel sequence was altered by screenChrome:\n%q", out)
	}
	if got := strings.Count(out, "\n") + 1; got != 10 {
		t.Fatalf("frame height = %d, want 10", got)
	}
}

// TestLoginCaptchaSixelRendering checks the captcha switches between sixel and
// text output based on the configured protocol.
func TestLoginCaptchaSixelRendering(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 200, G: 30, B: 30, A: 255})
		}
	}
	m := loginModel{capImg: img, imageProtocol: config.ImageProtocolSixel, useColor: true}
	lines := m.viewCaptcha(80, 4)
	if len(lines) != 4 {
		t.Fatalf("sixel captcha lines = %d, want 4", len(lines))
	}
	if !strings.Contains(lines[0], "\x1bPq") || !strings.Contains(lines[0], "\x1b\\") {
		t.Fatalf("first line is not a sixel DCS sequence: %q", lines[0])
	}

	m.imageProtocol = config.ImageProtocolText
	for _, line := range m.viewCaptcha(80, 4) {
		if strings.Contains(line, "\x1bPq") {
			t.Fatalf("text mode should not emit sixel data: %q", line)
		}
	}
}
