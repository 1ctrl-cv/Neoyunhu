package tui

import (
	"context"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"neoyunhu/internal/api"
	"neoyunhu/internal/cache"
	"neoyunhu/internal/captchaimg"
	"neoyunhu/internal/config"
	"neoyunhu/internal/logging"
	"neoyunhu/internal/sixel"
)

// chatImageMaxRows caps how many terminal rows an inline image may occupy.
const chatImageMaxRows = 12

// imageReserveMarker is a sentinel line emitted by the sixel renderer for the
// rows covered by an image. The layout code keeps the chat cells empty there
// and the vendored Bubble Tea renderer stops writing at the marker, so the
// image is not overwritten by spaces. NUL never appears in normal UI text.
const imageReserveMarker = "\x00"

// chatImageLoadedMsg carries a decoded image for inline chat rendering.
type chatImageLoadedMsg struct {
	url string
	img image.Image
	err error
}

// chatImageURL returns the absolute image URL of an image message, matching
// the URL handling used by cacheMediaCommand.
func chatImageURL(msg api.Message) string {
	if msg.ContentType != 2 {
		return ""
	}
	url := strings.TrimSpace(msg.Content.ImageURL)
	if url == "" {
		url = strings.TrimSpace(msg.Content.Image)
	}
	if url == "" {
		return ""
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		url = "https://chat-img.jwznb.com/" + strings.TrimLeft(url, "/")
	}
	return url
}

// chatImageLoaded reports whether the image is already available or known to
// have failed.
func (m mainWindowModel) chatImageLoaded(url string) (image.Image, bool) {
	if m.chatImages == nil {
		return nil, false
	}
	if img, ok := m.chatImages[url]; ok {
		return img, true
	}
	if m.chatImageFailed[url] {
		return nil, true
	}
	return nil, false
}

// prefetchChatImagesCmd starts downloads/decodes for image messages of the
// selected conversation that are not loaded yet.
func (m mainWindowModel) prefetchChatImagesCmd() tea.Cmd {
	conv := m.selectedConv()
	if conv == nil {
		return nil
	}
	if m.chatImageLoading == nil {
		return nil
	}
	var cmds []tea.Cmd
	seen := make(map[string]bool)
	for _, msg := range m.messages[conv.ChatID] {
		url := chatImageURL(msg)
		if url == "" || seen[url] {
			continue
		}
		seen[url] = true
		if _, loaded := m.chatImageLoaded(url); loaded {
			continue
		}
		if m.chatImageLoading[url] {
			continue
		}
		m.chatImageLoading[url] = true
		cmds = append(cmds, loadChatImageCommand(url))
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// loadChatImageCommand downloads (or reuses cached) and decodes an image.
func loadChatImageCommand(url string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		path, ok := cache.Exists(url)
		if !ok {
			var err error
			path, err = cache.DownloadToCache(ctx, nil, url, false)
			if err != nil {
				logging.Error("聊天图片下载失败: %v", err)
				return chatImageLoadedMsg{url: url, err: err}
			}
		}
		f, err := os.Open(path)
		if err != nil {
			logging.Error("聊天图片打开失败: %v", err)
			return chatImageLoadedMsg{url: url, err: err}
		}
		defer f.Close()
		img, format, err := image.Decode(f)
		if err != nil {
			logging.Error("聊天图片解码失败: %v", err)
			return chatImageLoadedMsg{url: url, err: err}
		}
		_ = format
		return chatImageLoadedMsg{url: url, img: downscaleChatImage(img, 1200)}
	}
}

// downscaleChatImage shrinks large images (nearest-neighbour) so keeping a few
// message images in memory stays cheap. Rendering scales them down further.
func downscaleChatImage(img image.Image, maxDim int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if maxDim <= 0 || (w <= maxDim && h <= maxDim) {
		return img
	}
	scale := float64(maxDim) / float64(maxInt(w, h))
	nw := maxInt(1, int(float64(w)*scale))
	nh := maxInt(1, int(float64(h)*scale))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		sy := b.Min.Y + y*b.Dy()/nh
		for x := 0; x < nw; x++ {
			sx := b.Min.X + x*b.Dx()/nw
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	return dst
}

// chatImageBodyLines renders an image message body once the image is loaded.
// ok is false when the image is not available (yet).
func (m mainWindowModel) chatImageBodyLines(msg api.Message, width int) ([]string, bool) {
	url := chatImageURL(msg)
	if url == "" {
		return nil, false
	}
	img, loaded := m.chatImageLoaded(url)
	if !loaded || img == nil {
		return nil, false
	}
	if m.imageProtocol == config.ImageProtocolSixel {
		if lines, ok := m.sixelChatImageLines(img, width); ok {
			return lines, true
		}
	}
	rendered := captchaimg.Render(img, captchaimg.Options{
		MaxCols: maxInt(16, width),
		MaxRows: chatImageMaxRows,
		Color:   colorEnabled(),
	})
	if rendered == "" {
		return nil, false
	}
	return strings.Split(rendered, "\n"), true
}

// sixelChatImageLines encodes img as sixel and reserves the rows the image
// covers with imageReserveMarker lines.
func (m mainWindowModel) sixelChatImageLines(img image.Image, width int) ([]string, bool) {
	seq, _, rows, err := sixel.Encode(img, sixel.Options{
		MaxCols: maxInt(16, width),
		MaxRows: chatImageMaxRows,
	})
	if err != nil || seq == "" {
		return nil, false
	}
	lines := []string{"\x1b7" + seq + "\x1b8"}
	for i := 1; i < maxInt(1, rows); i++ {
		lines = append(lines, imageReserveMarker)
	}
	return lines, true
}
