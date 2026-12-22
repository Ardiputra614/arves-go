package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsCountAndStayBounded(t *testing.T) {
	m := NewMetrics()
	h := m.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/boom" {
			w.WriteHeader(500)
		}
	}))
	for i := range 50 {
		r := httptest.NewRequest("GET", "/produk/"+strings.Repeat("x", i), nil)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/boom", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("BREW", "/", nil))
	var b strings.Builder
	m.Write(&b)
	out := b.String()
	for _, want := range []string{
		`arves_http_requests_total{method="GET",code="2xx"} 50`,
		`arves_http_requests_total{method="POST",code="5xx"} 1`,
		`arves_http_requests_total{method="OTHER",code="2xx"} 1`,
		`arves_http_errors_total 1`,
		`arves_http_request_duration_seconds_count 52`,
		`arves_http_in_flight 0`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "/produk") {
		t.Fatal("paths must never become labels")
	}
}

func TestMetricsHandlerAccess(t *testing.T) {
	m := NewMetrics()
	get := func(remote, auth string, token string) int {
		r := httptest.NewRequest("GET", "/metrics", nil)
		r.RemoteAddr = remote
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		w := httptest.NewRecorder()
		m.Handler(token).ServeHTTP(w, r)
		return w.Code
	}
	if get("127.0.0.1:5", "", "") != 200 || get("203.0.113.9:5", "", "") != 404 {
		t.Fatal("without a token only this machine may read metrics")
	}
	if get("203.0.113.9:5", "Bearer s3cret", "s3cret") != 200 || get("127.0.0.1:5", "Bearer nope", "s3cret") != 404 {
		t.Fatal("with a token, the token decides")
	}
}
