package realtime

import (
	"bufio"
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/web"
)

func wsServer(t *testing.T, h *Hub, got chan string) *httptest.Server {
	k := &web.Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv := httptest.NewServer(k.Serve(h.WebSocket(func(c *web.Context, ch string) bool { return ch != "secret" }, WSOptions{
		OnMessage: func(c *web.Context, ch string, msg []byte) { got <- ch + ":" + string(msg) },
	})))
	t.Cleanup(srv.Close)
	return srv
}

func dial(t *testing.T, srv *httptest.Server, channel, origin string) (net.Conn, *bufio.Reader, string) {
	t.Helper()
	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	req := "GET /?channel=" + channel + " HTTP/1.1\r\nHost: " + strings.TrimPrefix(srv.URL, "http://") +
		"\r\nUpgrade: websocket\r\nConnection: keep-alive, Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n"
	if origin != "" {
		req += "Origin: " + origin + "\r\n"
	}
	conn.Write([]byte(req + "\r\n"))
	br := bufio.NewReader(conn)
	res, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	return conn, br, res.Status + " " + res.Header.Get("Sec-WebSocket-Accept")
}

func clientFrame(op byte, payload []byte) []byte {
	mask := []byte{1, 2, 3, 4}
	b := []byte{0x80 | op, 0x80 | byte(len(payload))}
	b = append(b, mask...)
	for i, c := range payload {
		b = append(b, c^mask[i%4])
	}
	return b
}

func readFrame(t *testing.T, br *bufio.Reader) (byte, string) {
	t.Helper()
	var h [2]byte
	if _, err := io.ReadFull(br, h[:]); err != nil {
		t.Fatal(err)
	}
	n := int(h[1] & 0x7F)
	if n == 126 {
		var b [2]byte
		io.ReadFull(br, b[:])
		n = int(binary.BigEndian.Uint16(b[:]))
	}
	p := make([]byte, n)
	io.ReadFull(br, p)
	return h[0] & 0x0F, string(p)
}

func TestWebSocket(t *testing.T) {
	h := NewHub()
	got := make(chan string, 1)
	srv := wsServer(t, h, got)

	conn, br, status := dial(t, srv, "orders", "")
	if status != "101 Switching Protocols s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("handshake: %s", status)
	}
	for i := 0; h.Count("orders") == 0 && i < 100; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	h.Publish("orders", "created", map[string]int{"id": 7})
	if op, msg := readFrame(t, br); op != opText || msg != `{"event":"created","data":{"id":7}}` {
		t.Fatalf("event: %d %s", op, msg)
	}
	h.Publish("orders", "row", "<tr>hi</tr>")
	if _, msg := readFrame(t, br); msg != `{"event":"row","data":"\u003ctr\u003ehi\u003c/tr\u003e"}` {
		t.Fatalf("html event: %s", msg)
	}
	conn.Write(clientFrame(opText, []byte("halo")))
	select {
	case m := <-got:
		if m != "orders:halo" {
			t.Fatalf("message: %s", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("message not received")
	}
	conn.Write(clientFrame(opPing, []byte("p")))
	if op, msg := readFrame(t, br); op != opPong || msg != "p" {
		t.Fatalf("pong: %d %q", op, msg)
	}
	// An unmasked frame breaks the protocol and closes the connection.
	conn.Write([]byte{0x81, 0x01, 'x'})
	if op, _ := readFrame(t, br); op != opClose {
		t.Fatalf("want close, got %d", op)
	}
}

func TestWebSocketRefuses(t *testing.T) {
	srv := wsServer(t, NewHub(), make(chan string, 1))
	if _, _, s := dial(t, srv, "orders", "https://jahat.test"); !strings.HasPrefix(s, "403") {
		t.Fatalf("other site allowed: %s", s)
	}
	if _, _, s := dial(t, srv, "secret", ""); !strings.HasPrefix(s, "403") {
		t.Fatalf("channel not checked: %s", s)
	}
	if _, _, s := dial(t, srv, "orders", srv.URL); !strings.HasPrefix(s, "101") {
		t.Fatalf("same site refused: %s", s)
	}
}

func TestWebSocketTooBig(t *testing.T) {
	h := NewHub()
	k := &web.Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv := httptest.NewServer(k.Serve(h.WebSocket(nil, WSOptions{MaxMessage: 8})))
	defer srv.Close()
	conn, br, _ := dial(t, srv, "x", "")
	conn.Write(clientFrame(opText, []byte("lebih dari delapan")))
	if op, _ := readFrame(t, br); op != opClose {
		t.Fatalf("big message not refused: %d", op)
	}
}

// A client that connects and then goes silent (no pong, no close) is dropped
// after IdleTimeout instead of being kept forever.
func TestWebSocketDropsSilentClient(t *testing.T) {
	h := NewHub()
	k := &web.Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv := httptest.NewServer(k.Serve(h.WebSocket(nil, WSOptions{IdleTimeout: 200 * time.Millisecond})))
	t.Cleanup(srv.Close)
	conn, br, status := dial(t, srv, "orders", "")
	if !strings.HasPrefix(status, "101") {
		t.Fatal(status)
	}
	for h.Count("orders") == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.Copy(io.Discard, br); err != nil && !strings.Contains(err.Error(), "reset") {
		t.Fatalf("server kept the silent connection: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for h.Count("orders") != 0 {
		if time.Now().After(deadline) {
			t.Fatal("subscription of the silent client was not removed")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSSEEventNameCannotAddFields(t *testing.T) {
	got := sseEvent(Event{Name: "created\ndata: palsu\n\nevent: x", Data: "a\r\nb"})
	want := "event: created data: palsu  event: x\ndata: a\ndata: b\n\n"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

// A panic in OnMessage closes that connection; the server keeps running.
func TestWebSocketOnMessagePanicDoesNotCrash(t *testing.T) {
	h := NewHub()
	k := &web.Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	srv := httptest.NewServer(k.Serve(h.WebSocket(nil, WSOptions{
		OnMessage: func(*web.Context, string, []byte) { panic("rusak") },
	})))
	t.Cleanup(srv.Close)
	conn, br, status := dial(t, srv, "room", "")
	if !strings.HasPrefix(status, "101") {
		t.Fatal(status)
	}
	conn.Write(clientFrame(opText, []byte("hai")))
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	io.Copy(io.Discard, br) // the server closes this connection
	// still serving
	_, _, status = dial(t, srv, "room", "")
	if !strings.HasPrefix(status, "101") {
		t.Fatalf("server stopped answering after a panic: %s", status)
	}
}

func TestHubForgetsEmptyChannels(t *testing.T) {
	h := NewHub()
	for i := range 1000 {
		_, stop := h.Subscribe("private-user." + strconv.Itoa(i))
		stop()
	}
	h.mu.RLock()
	n := len(h.subs)
	h.mu.RUnlock()
	if n != 0 {
		t.Fatalf("hub still holds %d empty channels", n)
	}
}
