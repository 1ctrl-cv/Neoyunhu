package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"time"

	"yhchat-tui/internal/logging"
)

// wsGUID is the RFC 6455 handshake magic string.
const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// WebSocket opcodes.
const (
	wsOpContinuation byte = 0x0
	wsOpText         byte = 0x1
	wsOpBinary       byte = 0x2
	wsOpClose        byte = 0x8
	wsOpPing         byte = 0x9
	wsOpPong         byte = 0xA
)

// ErrWSClosed reports a closed WebSocket connection.
var ErrWSClosed = errors.New("WebSocket 连接已关闭")

// WSEventKind identifies a WebSocket event.
type WSEventKind string

// WebSocket event kinds.
const (
	WSEventConnected    WSEventKind = "connected"
	WSEventDisconnected WSEventKind = "disconnected"
	WSEventPush         WSEventKind = "push_message"
	WSEventEdit         WSEventKind = "edit_message"
	WSEventBlocked      WSEventKind = "blocked_message"
	WSEventRecall       WSEventKind = "recall_message"
	WSEventStream       WSEventKind = "stream_message"
	WSEventInviteApply  WSEventKind = "invite_apply"
	WSEventHeartbeatAck WSEventKind = "heartbeat_ack"
	WSEventDraft        WSEventKind = "draft_input"
	WSEventUnknown      WSEventKind = "unknown"
)

// WSEvent is one decoded realtime event.
type WSEvent struct {
	Kind   WSEventKind
	Cmd    string
	Push   *PushMessage
	Recall *RecallMessage
	Stream *StreamMessage
	Err    error

	// Raw is the Any.value payload for events the chat layer decodes itself
	// (currently draft_input).
	Raw []byte
}

// WSLoginInfo is the payload of the WebSocket "login" command.
type WSLoginInfo struct {
	UserID   string
	Token    string
	Platform string
	DeviceID string
}

// WSURLFromBase derives the realtime endpoint from the HTTP API base URL.
func WSURLFromBase(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" {
		return "wss://chat-ws-go.jwzhd.com/ws"
	}
	switch u.Hostname() {
	case "chat-go.jwzhd.com", "chat.jwzhd.com", "www.yhchat.com":
		return "wss://chat-ws-go.jwzhd.com/ws"
	}
	scheme := "ws"
	if u.Scheme == "https" || u.Scheme == "wss" {
		scheme = "wss"
	}
	return scheme + "://" + u.Host + "/ws"
}

// wsWriteTimeout bounds every client write so a dead peer cannot block the
// heartbeat and reconnect loop forever.
const wsWriteTimeout = 10 * time.Second

// wsStableConnection is how long a session must last before the reconnect
// backoff is reset to its minimum.
const wsStableConnection = 30 * time.Second

// WSClient maintains the realtime connection: it logs in, keeps the heartbeat
// running and reconnects with backoff. Events are published on a channel.
type WSClient struct {
	URL   string
	Login WSLoginInfo

	events chan WSEvent
	done   chan struct{}
	once   sync.Once
	wg     sync.WaitGroup

	mu      sync.Mutex
	conn    *WSConn
	started bool

	// Draft updates are fire-and-forget WebSocket writes. Sequence numbers
	// per chat let the client drop stale writes that were scheduled before a
	// newer one but execute later.
	draftMu  sync.Mutex
	draftSeq map[string]uint64

	// hbInterval is the heartbeat period (overridable in tests).
	hbInterval time.Duration
}

// NewWSClient creates a realtime client for the given HTTP API base URL.
func NewWSClient(baseURL string, login WSLoginInfo) *WSClient {
	return &WSClient{
		URL:        WSURLFromBase(baseURL),
		Login:      login,
		events:     make(chan WSEvent, 128),
		done:       make(chan struct{}),
		hbInterval: 25 * time.Second,
	}
}

// Events returns the event channel. It is closed when the client is shut down.
func (c *WSClient) Events() <-chan WSEvent { return c.events }

// Start launches the connection loop. Calling it more than once is a no-op.
func (c *WSClient) Start() {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return
	}
	c.started = true
	c.mu.Unlock()

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer close(c.events)
		c.run()
	}()
}

// Close shuts the client down and interrupts any active connection.
func (c *WSClient) Close() {
	c.once.Do(func() {
		close(c.done)
		c.mu.Lock()
		conn := c.conn
		c.mu.Unlock()
		if conn != nil {
			_ = conn.Close()
		}
	})
}

// run is the reconnect loop.
func (c *WSClient) run() {
	backoff := time.Second
	for {
		if c.stopped() {
			return
		}
		started := time.Now()
		err := c.session()
		if c.stopped() {
			return
		}
		sessionLength := time.Since(started)
		// A connection that stayed up for a while resets the backoff, so a
		// drop after hours of normal operation reconnects quickly instead of
		// waiting the maximum delay forever.
		if sessionLength >= wsStableConnection {
			backoff = time.Second
		}
		c.emit(WSEvent{Kind: WSEventDisconnected, Err: err})
		select {
		case <-c.done:
			return
		case <-time.After(backoff):
		}
		backoff = nextWSBackoff(backoff, sessionLength)
	}
}

// nextWSBackoff returns the delay before the next reconnect attempt. It resets
// to the minimum when the previous connection was stable, and doubles (capped
// at 30s) for rapid failures.
func nextWSBackoff(previous, sessionLength time.Duration) time.Duration {
	if sessionLength >= wsStableConnection {
		return time.Second
	}
	if previous < time.Second {
		return time.Second
	}
	next := previous * 2
	if next > 30*time.Second {
		return 30 * time.Second
	}
	return next
}

// stopped reports whether Close was called.
func (c *WSClient) stopped() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// emit publishes an event without blocking the connection loop.
func (c *WSClient) emit(ev WSEvent) {
	select {
	case c.events <- ev:
	case <-c.done:
	default:
		// Consumer is slow; drop the event rather than stalling the reader.
	}
}

// session dials once, logs in, keeps the heartbeat running and reads events.
func (c *WSClient) session() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	conn, err := DialWS(ctx, c.URL)
	if err != nil {
		return err
	}
	if c.stopped() {
		_ = conn.Close()
		return ErrWSClosed
	}
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.conn == conn {
			c.conn = nil
		}
		c.mu.Unlock()
		_ = conn.Close()
	}()

	// Close() must interrupt a blocked read handshake even though the read
	// deadline is 90s.
	sessionDone := make(chan struct{})
	go func() {
		select {
		case <-c.done:
			_ = conn.Close()
		case <-sessionDone:
		}
	}()
	defer close(sessionDone)

	loginPayload := map[string]any{
		"seq": randomWSToken(),
		"cmd": "login",
		"data": map[string]string{
			"userId":   c.Login.UserID,
			"token":    c.Login.Token,
			"platform": c.Login.Platform,
			"deviceId": c.Login.DeviceID,
		},
	}
	if err := conn.WriteJSON(loginPayload); err != nil {
		return fmt.Errorf("WebSocket 登录失败: %w", err)
	}
	logging.Info("WebSocket 已连接: %s", c.URL)
	c.emit(WSEvent{Kind: WSEventConnected})

	// Heartbeat loop.
	hbStop := make(chan struct{})
	var hbWG sync.WaitGroup
	hbWG.Add(1)
	go func() {
		defer hbWG.Done()
		interval := c.hbInterval
		if interval <= 0 {
			interval = 25 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-hbStop:
				return
			case <-c.done:
				return
			case <-ticker.C:
				if err := conn.WriteJSON(map[string]any{
					"seq":  randomWSToken(),
					"cmd":  "heartbeat",
					"data": map[string]any{},
				}); err != nil {
					// The write deadline expired: close the connection so the
					// read loop exits and the reconnect loop can take over.
					logging.Debug("WebSocket 心跳写入失败: %v", err)
					_ = conn.Close()
					return
				}
			}
		}
	}()
	defer func() {
		close(hbStop)
		hbWG.Wait()
	}()

	// Read loop.
	for {
		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		opcode, payload, readErr := conn.ReadMessage()
		if readErr != nil {
			_ = conn.Close() // unblock a heartbeat write before waiting for it
			logging.Info("WebSocket 连接结束: %v", readErr)
			return readErr
		}
		if opcode == wsOpText {
			// The server only sends text frames for protocol/login errors.
			text := strings.TrimSpace(string(payload))
			if runes := []rune(text); len(runes) > 200 {
				text = string(runes[:200]) + "…"
			}
			if text == "" {
				text = "服务端返回了文本错误帧"
			}
			return fmt.Errorf("WebSocket 服务端错误: %s", text)
		}
		event := decodeWSEvent(payload)
		logging.Debug("WebSocket 事件 cmd=%q kind=%s", event.Cmd, event.Kind)
		select {
		case c.events <- event:
		case <-c.done:
			return nil
		}
	}
}

// decodeWSEvent decodes one WsWrapper binary frame into an event.
func decodeWSEvent(payload []byte) WSEvent {
	wrapper, err := decodeWSWrapper(payload)
	if err != nil {
		return WSEvent{Kind: WSEventUnknown, Err: err}
	}
	cmd := strings.ToLower(wrapper.Cmd)
	switch {
	case cmd == "push_message":
		if push, pushErr := decodePushMessage(wrapper.Value); pushErr == nil {
			if push.DeleteTimestamp > 0 {
				return WSEvent{Kind: WSEventRecall, Cmd: wrapper.Cmd,
					Recall: &RecallMessage{ChatID: push.ChatID, ChatType: push.ChatType,
						MsgIDs: []string{push.MsgID}, MsgSeq: push.MsgSeq}}
			}
			return WSEvent{Kind: WSEventPush, Cmd: wrapper.Cmd, Push: push}
		}
		return WSEvent{Kind: WSEventUnknown, Cmd: wrapper.Cmd, Err: errWSDecode}
	case cmd == "edit_message":
		if push, pushErr := decodePushMessage(wrapper.Value); pushErr == nil {
			return WSEvent{Kind: WSEventEdit, Cmd: wrapper.Cmd, Push: push}
		}
		return WSEvent{Kind: WSEventUnknown, Cmd: wrapper.Cmd, Err: errWSDecode}
	case cmd == "blocked_message":
		if push, pushErr := decodePushMessage(wrapper.Value); pushErr == nil {
			return WSEvent{Kind: WSEventBlocked, Cmd: wrapper.Cmd, Push: push}
		}
		return WSEvent{Kind: WSEventUnknown, Cmd: wrapper.Cmd, Err: errWSDecode}
	case cmd == "stream_message":
		if stream, streamErr := decodeStreamMessage(wrapper.Value); streamErr == nil {
			return WSEvent{Kind: WSEventStream, Cmd: wrapper.Cmd, Stream: stream}
		}
		return WSEvent{Kind: WSEventUnknown, Cmd: wrapper.Cmd, Err: errWSDecode}
	case strings.Contains(cmd, "recall") || strings.Contains(cmd, "revoke"):
		// Prefer the sparse PushMessage shape when it carries a usable chat id.
		if push, pushErr := decodePushMessage(wrapper.Value); pushErr == nil && push.ChatID != "" && push.MsgID != "" {
			return WSEvent{Kind: WSEventRecall, Cmd: wrapper.Cmd,
				Recall: &RecallMessage{ChatID: push.ChatID, ChatType: push.ChatType,
					MsgIDs: []string{push.MsgID}, MsgSeq: push.MsgSeq}}
		}
		if recall, recallErr := decodeRecallMessage(wrapper.Value); recallErr == nil {
			return WSEvent{Kind: WSEventRecall, Cmd: wrapper.Cmd, Recall: recall}
		}
		return WSEvent{Kind: WSEventUnknown, Cmd: wrapper.Cmd, Err: errWSDecode}
	case cmd == "heartbeat_ack":
		return WSEvent{Kind: WSEventHeartbeatAck, Cmd: wrapper.Cmd}
	case cmd == "invite_apply":
		return WSEvent{Kind: WSEventInviteApply, Cmd: wrapper.Cmd}
	case cmd == "draft_input":
		return WSEvent{Kind: WSEventDraft, Cmd: wrapper.Cmd, Raw: wrapper.Value}
	default:
		return WSEvent{Kind: WSEventUnknown, Cmd: wrapper.Cmd}
	}
}

// randomWSToken returns a random hex string used as the seq value.
func randomWSToken() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf[:])
}

// ---------------------------------------------------------------------------
// Minimal RFC 6455 client

// WSConn is a client-side WebSocket connection.
type WSConn struct {
	conn    net.Conn
	br      *bufio.Reader
	writeMu sync.Mutex
}

// DialWS performs the HTTP Upgrade handshake and returns a WebSocket client.
func DialWS(ctx context.Context, rawURL string) (*WSConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("WebSocket 地址无效: %w", err)
	}
	if u.Host == "" {
		return nil, errors.New("WebSocket 地址缺少主机名")
	}
	host := u.Host
	switch u.Scheme {
	case "wss":
		if !strings.Contains(host, ":") {
			host += ":443"
		}
	case "ws":
		if !strings.Contains(host, ":") {
			host += ":80"
		}
	default:
		return nil, fmt.Errorf("不支持的 WebSocket 协议: %s", u.Scheme)
	}

	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if u.Scheme == "wss" {
		tlsDialer := &tls.Dialer{
			NetDialer: dialer,
			Config:    &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12},
		}
		conn, err = tlsDialer.DialContext(ctx, "tcp", host)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", host)
	}
	if err != nil {
		return nil, fmt.Errorf("连接 WebSocket 失败: %w", err)
	}

	keyBytes := make([]byte, 16)
	if _, err := rand.Read(keyBytes); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("生成 WebSocket key 失败: %w", err)
	}
	key := base64.StdEncoding.EncodeToString(keyBytes)

	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	request := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\nUser-Agent: %s\r\n\r\n",
		path, u.Host, key, userAgent)
	_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.WriteString(conn, request); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("发送 WebSocket 握手失败: %w", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))

	br := bufio.NewReader(conn)
	tp := textproto.NewReader(br)
	statusLine, err := tp.ReadLine()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("读取 WebSocket 握手响应失败: %w", err)
	}
	fields := strings.Fields(statusLine)
	if len(fields) < 2 || fields[1] != "101" {
		_ = conn.Close()
		return nil, fmt.Errorf("WebSocket 握手被拒绝: %s", statusLine)
	}
	headers, err := tp.ReadMIMEHeader()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("读取 WebSocket 响应头失败: %w", err)
	}
	expected := base64.StdEncoding.EncodeToString(sha1Digest(key + wsGUID))
	if got := headers.Get("Sec-WebSocket-Accept"); got != expected {
		_ = conn.Close()
		return nil, errors.New("WebSocket 握手校验失败")
	}
	_ = conn.SetReadDeadline(time.Time{})
	_ = conn.SetWriteDeadline(time.Time{})
	return &WSConn{conn: conn, br: br}, nil
}

// sha1Digest returns the SHA-1 digest of s.
func sha1Digest(s string) []byte {
	sum := sha1.Sum([]byte(s))
	return sum[:]
}

// WriteJSON sends v as a masked text frame.
func (c *WSConn) WriteJSON(v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.WriteMessage(wsOpText, payload)
}

// WriteMessage sends one masked frame.
func (c *WSConn) WriteMessage(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	// A peer that stops reading must not block the heartbeat forever.
	_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	return writeWSFrame(c.conn, opcode, payload)
}

// ReadMessage reads the next text/binary message, handling ping/pong and
// fragmented frames.
func (c *WSConn) ReadMessage() (byte, []byte, error) {
	var messageOpcode byte
	var payload []byte
	fragmented := false
	for {
		opcode, fin, data, err := readWSFrame(c.br)
		if err != nil {
			return 0, nil, err
		}
		switch opcode {
		case wsOpPing:
			if err := c.WriteMessage(wsOpPong, data); err != nil {
				return 0, nil, err
			}
			continue
		case wsOpPong:
			continue
		case wsOpClose:
			_ = c.WriteMessage(wsOpClose, data)
			return 0, nil, ErrWSClosed
		case wsOpContinuation:
			if !fragmented {
				return 0, nil, errors.New("WebSocket 分片帧缺少起始帧")
			}
			if len(payload)+len(data) > maxBodyBytes {
				return 0, nil, errors.New("WebSocket 消息过大")
			}
			payload = append(payload, data...)
			if fin {
				return messageOpcode, payload, nil
			}
		case wsOpText, wsOpBinary:
			if fragmented {
				return 0, nil, errors.New("WebSocket 上一个分片消息未完成")
			}
			messageOpcode = opcode
			payload = append(payload[:0], data...)
			if fin {
				return messageOpcode, payload, nil
			}
			fragmented = true
		default:
			return 0, nil, fmt.Errorf("未知的 WebSocket 帧类型: %d", opcode)
		}
	}
}

// Close closes the underlying connection.
func (c *WSConn) Close() error { return c.conn.Close() }

// SetReadDeadline forwards to the underlying connection.
func (c *WSConn) SetReadDeadline(t time.Time) error { return c.conn.SetReadDeadline(t) }

// writeWSFrame writes a masked client frame.
func writeWSFrame(w io.Writer, opcode byte, payload []byte) error {
	header := make([]byte, 0, 14)
	header = append(header, 0x80|opcode) // FIN + opcode
	length := len(payload)
	switch {
	case length < 126:
		header = append(header, byte(length)|0x80) // mask bit
	case length <= 0xFFFF:
		header = append(header, 126|0x80, byte(length>>8), byte(length))
	default:
		header = append(header, 127|0x80)
		for shift := 56; shift >= 0; shift -= 8 {
			header = append(header, byte(uint64(length)>>uint(shift)))
		}
	}
	mask := make([]byte, 4)
	if _, err := rand.Read(mask); err != nil {
		return err
	}
	header = append(header, mask...)
	masked := make([]byte, length)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err := w.Write(masked)
	return err
}

// readWSFrame reads one frame. It returns whether the frame was final.
func readWSFrame(r *bufio.Reader) (opcode byte, fin bool, payload []byte, err error) {
	var head [2]byte
	if _, err = io.ReadFull(r, head[:]); err != nil {
		return 0, false, nil, err
	}
	if head[0]&0x70 != 0 {
		return 0, false, nil, errors.New("WebSocket 帧包含未知 RSV 位")
	}
	fin = head[0]&0x80 != 0
	opcode = head[0] & 0x0F
	switch opcode {
	case wsOpContinuation, wsOpText, wsOpBinary, wsOpClose, wsOpPing, wsOpPong:
	default:
		return 0, false, nil, fmt.Errorf("未知的 WebSocket 帧类型: %d", opcode)
	}
	masked := head[1]&0x80 != 0
	length := uint64(head[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err = io.ReadFull(r, ext[:]); err != nil {
			return 0, false, nil, err
		}
		length = uint64(ext[0])<<8 | uint64(ext[1])
	case 127:
		var ext [8]byte
		if _, err = io.ReadFull(r, ext[:]); err != nil {
			return 0, false, nil, err
		}
		length = 0
		for _, b := range ext {
			length = length<<8 | uint64(b)
		}
	}
	if opcode >= wsOpClose {
		// Control frames must not be fragmented and are limited to 125 bytes.
		if !fin {
			return 0, false, nil, errors.New("WebSocket 控制帧不允许分片")
		}
		if length > 125 {
			return 0, false, nil, errors.New("WebSocket 控制帧过长")
		}
	}
	if length > maxBodyBytes {
		return 0, false, nil, errors.New("WebSocket 帧过大")
	}
	var mask [4]byte
	if masked {
		if _, err = io.ReadFull(r, mask[:]); err != nil {
			return 0, false, nil, err
		}
	}
	payload = make([]byte, length)
	if _, err = io.ReadFull(r, payload); err != nil {
		return 0, false, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return opcode, fin, payload, nil
}
