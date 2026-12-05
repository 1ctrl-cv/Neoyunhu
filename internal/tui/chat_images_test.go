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
	m := newMainWindowModel(nil, "", nil)
	m.imageProtocol = config.ImageProtocolText
	m.chatImages[chatImageURL(testImageMessage())] = testChatImage()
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

// TestChatInlineImageIsAlwaysTextThumbnail checks that even with the sixel
// protocol the scrolling message area never receives a DCS sequence: sixel
// bitmaps cannot be repainted reliably there. Sixel is used by the full-screen
// viewer opened with "b" instead.
func TestChatInlineImageIsAlwaysTextThumbnail(t *testing.T) {
	m := newMainWindowModel(nil, "", nil)
	m.imageProtocol = config.ImageProtocolSixel
	m.chatImages[chatImageURL(testImageMessage())] = testChatImage()
	lines := m.messageBodyLines(testImageMessage(), 40)
	if len(lines) == 0 {
		t.Fatal("no body lines")
	}
	for _, line := range lines {
		if strings.Contains(line, "\x1bP") || strings.Contains(line, imageReserveMarker) {
			t.Fatalf("message area got graphics/placeholder line under sixel protocol: %q", line)
		}
	}
}

// TestChatImageThumbnailsStayOutOfFrameGraphics checks the composed message
// lines contain no sixel DCS sequences (which would be emitted inside the
// scrolling frame and corrupt it).
func TestChatImageThumbnailsStayOutOfFrameGraphics(t *testing.T) {
	m := newMainWindowModel(nil, "", nil)
	m.imageProtocol = config.ImageProtocolSixel
	m.chatImages[chatImageURL(testImageMessage())] = testChatImage()
	m.messages["c1"] = []api.Message{testImageMessage()}
	m.conversations = []api.Conversation{{ChatID: "c1", ChatType: 2, Name: "测试群"}}
	m.filtered = m.conversations
	m.selectedMsg = 0
	m.msgFollow = true
	m.resize(120, 40)
	for _, line := range m.messageLines() {
		if strings.Contains(line, "\x1bP") {
			t.Fatalf("sixel sequence leaked into the message frame: %q", line)
		}
	}
}
