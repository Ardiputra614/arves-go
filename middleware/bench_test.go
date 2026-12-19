package middleware

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The middleware every app gets, in front of a handler that writes "ok".
// Run with: go test -run '^$' -bench . -benchmem ./middleware
func BenchmarkDefaultStack(b *testing.B) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	h := RequestID(Logger(slog.New(slog.NewTextHandler(io.Discard, nil)))(
		SecureHeaders(true, "")(BodyLimit(10 << 20)(ok))))
	req := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}

func BenchmarkRateLimit(b *testing.B) {
	h := RateLimit(1<<30, time.Minute, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	req := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}
