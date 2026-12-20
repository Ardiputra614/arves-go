package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTrustProxies(t *testing.T) {
	var seen string
	h := TrustProxies("127.0.0.1/8", "10.0.0.0/8")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = ClientIP(r)
	}))
	cases := []struct{ remote, xff, real, want string }{
		{"127.0.0.1:5000", "203.0.113.7", "", "203.0.113.7"},           // nginx on this machine
		{"127.0.0.1:5000", "1.2.3.4, 203.0.113.7", "", "203.0.113.7"},  // visitor sent a fake first hop
		{"127.0.0.1:5000", "203.0.113.7, 10.0.0.5", "", "203.0.113.7"}, // two of our proxies
		{"127.0.0.1:5000", "", "198.51.100.9", "198.51.100.9"},         // X-Real-IP only
		{"127.0.0.1:5000", "bukan-ip", "", "127.0.0.1"},                // broken header: keep the peer
		{"198.51.100.1:5000", "127.0.0.1", "", "198.51.100.1"},         // not our proxy: header ignored
		{"[::1]:5000", "2001:db8::1", "", "127.0.0.1"},                 // ::1 is not in the list here
		{"127.0.0.1:5000", "10.0.0.9, 10.0.0.5", "", "10.0.0.9"},       // only our proxies: first hop
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if c.real != "" {
			r.Header.Set("X-Real-IP", c.real)
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
		want := c.want
		if c.remote == "[::1]:5000" {
			want = "::1"
		}
		if seen != want {
			t.Errorf("%s with %q/%q: got %s, want %s", c.remote, c.xff, c.real, seen, want)
		}
	}
}

// Behind a proxy, each visitor gets their own rate-limit bucket.
func TestRateLimitBehindProxyIsPerVisitor(t *testing.T) {
	h := TrustProxies("127.0.0.1")(RateLimit(2, time.Minute, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	call := func(visitor string) int {
		r := httptest.NewRequest("POST", "/login", nil)
		r.RemoteAddr = "127.0.0.1:4000"
		r.Header.Set("X-Forwarded-For", visitor)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	call("203.0.113.1")
	call("203.0.113.1")
	if code := call("203.0.113.1"); code != http.StatusTooManyRequests {
		t.Fatalf("third try from the same visitor: %d", code)
	}
	if code := call("203.0.113.2"); code != http.StatusOK {
		t.Fatalf("another visitor was blocked by the first one's limit: %d", code)
	}
}

func TestIsHTTPSFromTrustedProxyOnly(t *testing.T) {
	var got bool
	h := TrustProxies("127.0.0.1")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = IsHTTPS(r) }))
	for _, c := range []struct {
		remote, proto string
		want          bool
	}{
		{"127.0.0.1:1", "https", true},
		{"127.0.0.1:1", "http", false},
		{"127.0.0.1:1", "https, http", true},
		{"203.0.113.1:1", "https", false}, // anyone can send the header
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		r.Header.Set("X-Forwarded-Proto", c.proto)
		h.ServeHTTP(httptest.NewRecorder(), r)
		if got != c.want {
			t.Errorf("%s %s: %v", c.remote, c.proto, got)
		}
	}
}
