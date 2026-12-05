package tui

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"neoyunhu/internal/api"
	"neoyunhu/internal/config"
)

func testChatImage() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 32; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(20 + x*6), G: uint8(200 - y*6), B: 120, A: 255})
		}
	}
	return img
}

func testImageMessage() api.Message {
	return api.Message{
		MsgID:       "img-1",
		ContentType: 2,
		Sender:      api.Sender{ID: "u1", Name: "小明"},
		TimestampMs: 1710000000000,
		Content: api.MessageContent{
			ImageURL: "https://chat-img.jwznb.com/test.png",
			Width:    32,
			Height:   24,
		},
	}
}

// TestChatInlineImageTextMode checks a loaded image replaces the [图片]
// placeholder with half-block text output.
func TestChatInlineImageTextMode(t *testing.T) {
	img := testChatImage()
	m := newMainWindowModel(nil, "", nil)
	m.imageProtocol = config.ImageProtocolText
	url := chatImageURL(testImageMessage())
	m.chatImages[url] = img
	lines := m.messageBodyLines(testImageMessage(), 40)
	if len(lines) == 0 {
		t.Fatal("no body lines")
	}
	for _, line := range lines {
		if strings.Contains(line, "[图片]") {
			t.Fatalf("image still rendered as placeholder: %q", lines)
		}
	}
}

// TestChatInlineImageSixelMode checks sixel mode emits a DCS sequence plus NUL
// reserve rows.
func TestChatInlineImageSixelMode(t *testing.T) {
	img := testChatImage()
	m := newMainWindowModel(nil, "", nil)
	m.imageProtocol = config.ImageProtocolSixel
	url := chatImageURL(testImageMessage())
	m.chatImages[url] = img
	lines := m.messageBodyLines(testImageMessage(), 40)
	if len(lines) < 2 {
		t.Fatalf("sixel body lines = %d, want >= 2", len(lines))
	}
	if !strings.Contains(lines[0], "\x1bPq") || !strings.Contains(lines[0], "\x1b\\") {
		t.Fatalf("first line is not sixel: %q", lines[0])
	}
	for _, line := range lines[1:] {
		if line != imageReserveMarker {
			t.Fatalf("reserve line = %q, want marker", line)
		}
	}
}

// TestChatSixelImageReachesFrame checks the reserve marker and DCS sequence
// survive the column/frame composition (they must not be padded over).
func TestChatSixelImageReachesFrame(t *testing.T) {
	m := newMainWindowModel(nil, "", nil)
	m.imageProtocol = config.ImageProtocolSixel
	url := chatImageURL(testImageMessage())
	m.chatImages[url] = testChatImage()
	m.messages["c1"] = []api.Message{testImageMessage()}
	m.selectedMsg = 0
	conv := api.Conversation{ChatID: "c1", ChatType: 2, Name: "测试群"}
	m.conversations = []api.Conversation{conv}
	m.filtered = []api.Conversation{conv}
	m.imageProtocol = config.ImageProtocolSixel
	m.msgFollow = true
	m.resize(120, 40)
	lines := m.messageLines()
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "\x1bPq") {
		t.Fatalf("sixel sequence missing from message lines")
	}
	if !strings.Contains(joined, imageReserveMarker) {
		t.Fatalf("reserve marker missing from message lines")
	}
}
