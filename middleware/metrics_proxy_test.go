package middleware

import (
	"net/http/httptest"
	"testing"
)

// A proxy on this machine makes every visitor look local.
func TestMetricsWithoutTokenRefusesProxiedRequests(t *testing.T) {
	h := NewMetrics().Handler("")
	for header, want := range map[string]int{"": 200, "X-Forwarded-For": 404, "X-Real-IP": 404, "Forwarded": 404} {
		r := httptest.NewRequest("GET", "/metrics", nil)
		r.RemoteAddr = "127.0.0.1:1"
		if header != "" {
			r.Header.Set(header, "127.0.0.1")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%q: %d, want %d", header, w.Code, want)
		}
	}
}
