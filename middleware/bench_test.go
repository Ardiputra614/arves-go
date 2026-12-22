package middleware

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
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

// RateLimitWith through a store (an in-process fake), to show the cost of
// the store path itself without network.
func BenchmarkRateLimitWithStore(b *testing.B) {
	h := RateLimitWith(RateOptions{Name: "b", Limit: 1 << 30, Store: &fakeStore{}})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	req := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}

// RateLimitWith with Redis: one EVAL round trip per request. Needs REDIS_ADDR.
func BenchmarkRateLimitRedis(b *testing.B) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		b.Skip("REDIS_ADDR not set")
	}
	store := RedisRateStore(redis.New(redis.Options{Addr: addr}), "bench")
	h := RateLimitWith(RateOptions{Name: "b", Limit: 1 << 30, Store: store})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	req := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}

func BenchmarkMetrics(b *testing.B) {
	h := NewMetrics().Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	req := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}
