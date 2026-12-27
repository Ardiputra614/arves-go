package middleware

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAutoBlock(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := AutoBlock(AutoBlockOptions{Limit: 3, Block: time.Hour, Log: quiet})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
		}
	}))
	get := func(addr, path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for range 10 {
		if get("9.9.9.9:1", "/") != 200 {
			t.Fatal("answered requests never count")
		}
	}
	for _, p := range []string{"/.env", "/wp-admin", "/backup.sql"} {
		if get("1.2.3.4:1", p) != 404 {
			t.Fatal(p)
		}
	}
	if got := get("1.2.3.4:1", "/"); got != 429 {
		t.Fatalf("blocked client got %d", got)
	}
	if get("5.6.7.8:1", "/") != 200 {
		t.Fatal("another client is not blocked")
	}
	for range 10 {
		get("127.0.0.1:1", "/x")
	}
	if get("127.0.0.1:1", "/") != 200 {
		t.Fatal("loopback is never blocked")
	}
}
