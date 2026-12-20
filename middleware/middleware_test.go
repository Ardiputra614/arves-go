package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"time"
)

var ok = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

func TestCORSWildcardNeverSendsCredentials(t *testing.T) {
	h := CORS(CORSOptions{Origins: []string{"*"}, Credentials: true})(ok)
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Origin", "https://jahat.test")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("allow origin %q, want *", got)
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatal(`"*" with credentials would let any site act as the user`)
	}
}

func TestCORSListedOrigins(t *testing.T) {
	h := CORS(CORSOptions{Origins: []string{"https://app.test"}, Credentials: true})(ok)
	for origin, want := range map[string]string{"https://app.test": "https://app.test", "https://jahat.test": "", "": ""} {
		r := httptest.NewRequest("GET", "/", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != want {
			t.Errorf("%q: allow origin %q, want %q", origin, got, want)
		}
		if w.Header().Get("Vary") != "Origin" {
			t.Errorf("%q: Vary: Origin is needed on every answer so caches keep origins apart", origin)
		}
	}
}

func TestRateLimitConcurrent(t *testing.T) {
	h := RateLimit(50, time.Minute, func(*http.Request) string { return "sama" })(ok)
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
			mu.Lock()
			codes[w.Code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if codes[200] != 50 || codes[429] != 150 {
		t.Fatalf("want exactly 50 allowed and 150 refused, got %v", codes)
	}
}

func TestRateLimitStartsNoGoroutines(t *testing.T) {
	before := runtime.NumGoroutine()
	for range 100 {
		_ = RateLimit(10, time.Second, nil)
	}
	time.Sleep(20 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Fatalf("each RateLimit leaked a goroutine: %d before, %d after", before, after)
	}
}

func TestRateLimitBoundedMemory(t *testing.T) {
	l := newLimiter(5, time.Minute, nil, 100)
	now := time.Now()
	for i := range 100 {
		if ok, _, _ := l.allow(fmt.Sprint("ip", i), now); !ok {
			t.Fatal("the first 100 clients fit")
		}
	}
	if ok, _, _ := l.allow("satu-lagi", now); ok {
		t.Fatal("a new client beyond the cap must wait")
	}
	if len(l.buckets) > 100 {
		t.Fatalf("map grew to %d", len(l.buckets))
	}
	// Once the window passes, old entries are swept and new clients fit again.
	if ok, _, _ := l.allow("satu-lagi", now.Add(2*time.Minute)); !ok || len(l.buckets) != 1 {
		t.Fatalf("expired entries must be swept, %d left", len(l.buckets))
	}
}

func TestRateLimitIPv6Network(t *testing.T) {
	a := httptest.NewRequest("GET", "/", nil)
	a.RemoteAddr = "[2001:db8:1:2::1]:5000"
	b := httptest.NewRequest("GET", "/", nil)
	b.RemoteAddr = "[2001:db8:1:2:ffff::9]:6000"
	c := httptest.NewRequest("GET", "/", nil)
	c.RemoteAddr = "[2001:db8:1:3::1]:5000"
	if clientNet(a) != clientNet(b) {
		t.Fatal("addresses in one /64 must share a limit")
	}
	if clientNet(a) == clientNet(c) {
		t.Fatal("different /64 networks must not share a limit")
	}
	v4 := httptest.NewRequest("GET", "/", nil)
	v4.RemoteAddr = "203.0.113.7:1234"
	if clientNet(v4) != "203.0.113.7" {
		t.Fatal(clientNet(v4))
	}
}
