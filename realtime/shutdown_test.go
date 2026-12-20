package realtime

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/web"
)

// Open streams must end when the server starts to shut down, or graceful
// shutdown waits for them until it gives up.
func TestStreamsEndOnShutdown(t *testing.T) {
	h := NewHub()
	k := &web.Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	closing := make(chan struct{})
	handler := k.Serve(h.Handler(nil))
	r := httptest.NewRequest("GET", "/?channel=orders", nil)
	r = r.WithContext(web.WithClosing(r.Context(), closing))
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { handler.ServeHTTP(w, r); close(done) }()
	time.Sleep(50 * time.Millisecond)
	close(closing)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the SSE stream kept running after shutdown began")
	}

	closing2 := make(chan struct{})
	srv := httptest.NewUnstartedServer(k.Serve(h.WebSocket(nil, WSOptions{})))
	srv.Config.BaseContext = func(net.Listener) context.Context { return web.WithClosing(context.Background(), closing2) }
	srv.Start()
	defer srv.Close()
	conn, br, status := dial(t, srv, "orders", "")
	if !strings.HasPrefix(status, "101") {
		t.Fatal(status)
	}
	close(closing2)
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if op, _ := readFrame(t, br); op != opClose {
		t.Fatalf("want a close frame when shutdown begins, got op %d", op)
	}
}
