package foundation

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/web"
)

func TestHealthEndpoints(t *testing.T) {
	a := newApp(t, cfg(), Options{})
	a.HealthCheck("redis", func(context.Context) error { return nil })
	get := func(path string) (int, string) {
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code, w.Body.String()
	}
	for _, p := range []string{"/health", "/healthz", "/livez"} {
		if code, body := get(p); code != 200 || !strings.Contains(body, `"ok"`) {
			t.Fatalf("%s: %d %s", p, code, body)
		}
	}
	if code, body := get("/readyz"); code != 200 || body != `{"checks":{"redis":"ok"},"status":"ok"}`+"\n" {
		t.Fatalf("ready: %d %q", code, body)
	}
	// A failing check: 503, its name, but never the error text.
	a.HealthCheck("database", func(context.Context) error {
		return errors.New("dial tcp 10.0.0.5:5432: password=rahasia")
	})
	code, body := get("/readyz")
	if code != 503 || !strings.Contains(body, `"database":"fail"`) || strings.Contains(body, "rahasia") || strings.Contains(body, "10.0.0.5") {
		t.Fatalf("failing check: %d %s", code, body)
	}
	// A check that hangs fails after its time limit instead of holding the probe.
	a.HealthCheck("database", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	a.HealthCheck("panics", func(context.Context) error { panic("x") })
	start := time.Now()
	if code, body := get("/readyz"); code != 503 || !strings.Contains(body, `"panics":"fail"`) {
		t.Fatalf("hanging and panicking checks: %d %s", code, body)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("readiness took too long")
	}
	// While stopping, /readyz says so and the load balancer stops sending traffic.
	a.health.stopping.Store(true)
	if code, _ := get("/readyz"); code != 503 {
		t.Fatalf("stopping: %d", code)
	}
}

// An app that had its own GET /health before it was built in keeps it, with
// its name, and a catch-all page does not take /health over.
func TestAppKeepsItsOwnHealthRoute(t *testing.T) {
	get := func(a *App) string {
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
		return w.Body.String()
	}
	page := func(text string) web.Handler {
		return func(c *web.Context) error { return c.Text(200, text) }
	}
	a := newApp(t, cfg(), Options{})
	a.Router.Get("/health", page("milik app")).Name("health")
	if err := a.Router.Err(); err != nil {
		t.Fatal(err)
	}
	if body := get(a); body != "milik app" {
		t.Fatalf("own route: %q", body)
	}
	b := newApp(t, cfg(), Options{})
	b.Router.Get("/{slug}", page("halaman"))
	if body := get(b); !strings.Contains(body, `"status":"ok"`) {
		t.Fatalf("catch-all: %q", body)
	}
}

func TestMetricsAreOffByDefaultAndPrivate(t *testing.T) {
	a := newApp(t, cfg(), Options{})
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 404 || a.Metrics != nil {
		t.Fatalf("metrics must be off unless METRICS_ENABLED=true: %d", w.Code)
	}
	t.Setenv("METRICS_ENABLED", "true")
	t.Setenv("METRICS_TOKEN", "rahasia-metrics")
	b := newApp(t, cfg(), Options{})
	b.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/livez", nil))
	w = httptest.NewRecorder()
	b.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 404 {
		t.Fatalf("metrics without the token: %d", w.Code)
	}
	r := httptest.NewRequest("GET", "/metrics", nil)
	r.Header.Set("Authorization", "Bearer rahasia-metrics")
	w = httptest.NewRecorder()
	b.Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `arves_http_requests_total{method="GET",code="2xx"}`) {
		t.Fatalf("metrics with the token: %d %s", w.Code, w.Body.String())
	}
}

func TestProductionConfigIsChecked(t *testing.T) {
	c := cfg()
	c.Env, c.Debug = "production", false
	for key, ok := range map[string]bool{
		"":                                   false,
		"pendek":                             false,
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa": false,
		"abababababababababababababababab":   false,
		"base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=": true,
	} {
		c.Key = key
		err := (&c).Validate()
		if (err == nil) != ok {
			t.Errorf("APP_KEY %q: %v", key, err)
		}
	}
	c.Debug = true
	c.Key = "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	if err := (&c).Validate(); err == nil {
		t.Fatal("debug in production must be refused")
	}
	var _ config.App = c
}
