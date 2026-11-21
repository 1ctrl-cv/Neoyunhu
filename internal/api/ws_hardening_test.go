package api

import (
	"bufio"
	"bytes"
	"testing"
	"time"
)

// rawFrame builds an unmasked frame for ReadMessage tests.
func rawFrame(fin bool, opcode byte, payload []byte) []byte {
	head := opcode
	if fin {
		head |= 0x80
	}
	out := []byte{head, byte(len(payload))}
	return append(out, payload...)
}

func newReadConn(data []byte) *WSConn {
	return &WSConn{br: bufio.NewReader(bytes.NewReader(data))}
}

func TestReadMessageValidFragmentation(t *testing.T) {
	var buf bytes.Buffer
	buf.Write(rawFrame(false, wsOpText, []byte("he")))
	buf.Write(rawFrame(true, wsOpContinuation, []byte("llo")))
	conn := newReadConn(buf.Bytes())
	opcode, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	if opcode != wsOpText || string(payload) != "hello" {
		t.Fatalf("message = %d/%q", opcode, payload)
	}
}

func TestReadMessageRejectsInvalidFragmentation(t *testing.T) {
	cases := map[string][]byte{
		"continuation without start": rawFrame(true, wsOpContinuation, []byte("x")),
		"new frame while fragmented": append(
			rawFrame(false, wsOpText, []byte("a")),
			rawFrame(true, wsOpBinary, []byte("b"))...),
		"fragmented ping": rawFrame(false, wsOpPing, nil),
	}
	for name, data := range cases {
		if _, _, err := newReadConn(data).ReadMessage(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestReadFrameRejectsProtocolViolations(t *testing.T) {
	rsv := []byte{0x80 | 0x40 | wsOpText, 0}
	if _, _, _, err := readWSFrame(bufio.NewReader(bytes.NewReader(rsv))); err == nil {
		t.Error("RSV bits were accepted")
	}

	oversizedControl := []byte{0x80 | wsOpPing, 126, 0, 126}
	if _, _, _, err := readWSFrame(bufio.NewReader(bytes.NewReader(oversizedControl))); err == nil {
		t.Error("oversized control frame was accepted")
	}

	unknownOpcode := []byte{0x80 | 0x03, 0}
	if _, _, _, err := readWSFrame(bufio.NewReader(bytes.NewReader(unknownOpcode))); err == nil {
		t.Error("unknown opcode was accepted")
	}
}

func TestNextWSBackoff(t *testing.T) {
	if got := nextWSBackoff(time.Second, 2*time.Minute); got != time.Second {
		t.Fatalf("stable connection backoff = %v", got)
	}
	if got := nextWSBackoff(time.Second, time.Second); got != 2*time.Second {
		t.Fatalf("first retry backoff = %v", got)
	}
	if got := nextWSBackoff(20*time.Second, time.Second); got != 30*time.Second {
		t.Fatalf("backoff cap = %v", got)
	}
	if got := nextWSBackoff(30*time.Second, time.Second); got != 30*time.Second {
		t.Fatalf("max backoff = %v", got)
	}
}

func TestWSClientStartTwiceAndClose(t *testing.T) {
	srv := newTestWSServer(t)
	client := NewWSClient(srv.URL(), WSLoginInfo{
		UserID: "u-1", Token: "tok", Platform: "windows", DeviceID: "dev-1",
	})
	client.hbInterval = time.Hour
	client.Start()
	client.Start() // must be a no-op instead of panicking on double close

	deadline := time.After(5 * time.Second)
	for {
		select {
		case event, ok := <-client.Events():
			if !ok {
				return
			}
			if event.Kind == WSEventConnected {
				client.Close()
			}
		case <-deadline:
			client.Close()
			t.Fatal("events channel did not close after Close")
		}
	}
}
