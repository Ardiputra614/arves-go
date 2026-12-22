package foundation

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/web"
)

func cfg() config.App {
	return config.App{Name: "Test", Env: "testing", Lang: "en", Timezone: "UTC", Port: 8080, Debug: true}
}

var views = fstest.MapFS{
	"layouts/app.html":     {Data: []byte(`<main>{{template "content" .}}</main>`)},
	"components/card.html": {Data: []byte(`<b>{{.Title}}</b>`)},
	"home.html":            {Data: []byte(`<h1>{{.Name}}</h1>{{template "components/card" dict "Title" "x"}}<a href="{{route "show" 7}}">s</a>`)},
	"plain.html":           {Data: []byte("{{/* layout: none */}}plain")},
	"broken.html":          {Data: []byte("line1\n{{ .Missing.Field }}")},
	"typo.html":            {Data: []byte("\n\n{{ rupia 5 }}")},
}

func newApp(t *testing.T, c config.App, o Options) *App {
	t.Helper()
	if o.Logger == nil {
		o.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	a, err := New(c, o)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func do(a *App, method, path, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, req)
	return w
}

func TestPageWithLayoutAndEscaping(t *testing.T) {
	a := newApp(t, cfg(), Options{Views: views})
	a.Router.Get("/", func(c *web.Context) error { return c.View("home", web.Map{"Name": "<script>"}) })
	a.Router.Get("/p/{id}", func(c *web.Context) error { return c.Text(200, c.Param("id")) }).Name("show")
	a.Router.Get("/plain", func(c *web.Context) error { return c.View("plain", nil) })

	body := do(a, "GET", "/", "").Body.String()
	for _, want := range []string{"<main><h1>&lt;script&gt;</h1>", "<b>x</b>", `href="/p/7"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}
	if got := do(a, "GET", "/plain", "").Body.String(); got != "plain" {
		t.Errorf("layout none = %q", got)
	}
}

func TestViewErrorsPointAtFileAndLine(t *testing.T) {
	a := newApp(t, cfg(), Options{Views: views})
	a.Router.Get("/broken", func(c *web.Context) error { return c.View("broken", web.Map{}) })
	a.Router.Get("/typo", func(c *web.Context) error { return c.View("typo", nil) })
	a.Router.Get("/missing", func(c *web.Context) error { return c.View("nope", nil) })

	cases := map[string]string{
		"/broken":  "resources/views/broken.html:2",
		"/typo":    "ARV-VIEW-007  resources/views/typo.html:3",
		"/missing": "ARV-VIEW-001",
	}
	for path, want := range cases {
		w := do(a, "GET", path, "")
		if w.Code != 500 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: code %d, want %q in\n%s", path, w.Code, want, w.Body.String())
		}
	}
}

func TestErrorsAsJSON(t *testing.T) {
	a := newApp(t, cfg(), Options{Views: views})
	w := do(a, "GET", "/nothing", "application/json")
	var p map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err, w.Body.String())
	}
	if w.Code != 404 || p["code"] != "ARV-ROUTE-404" || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("got %d %v", w.Code, p)
	}
	if p["request_id"] == "" || w.Header().Get("X-Request-ID") == "" {
		t.Error("request id missing")
	}
}

func TestAPIModeAndPanic(t *testing.T) {
	c := cfg()
	c.API = true
	a := newApp(t, c, Options{Views: views, CORS: &middleware.CORSOptions{Origins: []string{"https://app.test"}}})
	a.Router.Get("/v", func(c *web.Context) error { return c.View("home", nil) })
	a.Router.Get("/boom", func(c *web.Context) error { var m map[string]int; m["x"] = 1; return nil })

	if w := do(a, "GET", "/v", ""); !strings.Contains(w.Body.String(), "ARV-VIEW-005") {
		t.Errorf("api mode should refuse views: %s", w.Body.String())
	}
	w := do(a, "GET", "/boom", "")
	if w.Code != 500 || !strings.Contains(w.Body.String(), "ARV-HTTP-500") || !strings.Contains(w.Body.String(), "app_test.go") {
		t.Errorf("panic: %d %s", w.Code, w.Body.String())
	}

	req := httptest.NewRequest("OPTIONS", "/v", nil)
	req.Header.Set("Origin", "https://app.test")
	req.Header.Set("Access-Control-Request-Method", "GET")
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "https://app.test" {
		t.Errorf("cors preflight: %d %v", rec.Code, rec.Header())
	}
}

func TestDuplicateRouteName(t *testing.T) {
	a := newApp(t, cfg(), Options{})
	h := func(c *web.Context) error { return nil }
	a.Router.Get("/a", h).Name("same")
	a.Router.Get("/b", h).Name("same")
	e, ok := errs.As(a.Router.Err())
	if !ok || e.Code != "ARV-ROUTE-001" || !strings.Contains(e.Error(), "app_test.go") {
		t.Fatalf("want ARV-ROUTE-001 with file, got %v", a.Router.Err())
	}
	if _, err := a.Router.URL("same", 1); err == nil {
		t.Error("too many params should fail")
	}
}

func TestRedirectStaysLocal(t *testing.T) {
	a := newApp(t, cfg(), Options{})
	a.Router.Get("/go", func(c *web.Context) error { return c.Redirect(c.Query("to")) })
	for to, want := range map[string]string{"/ok": "/ok", "//evil.com": "/", "https://evil.com": "/", "/\\evil.com": "/"} {
		w := do(a, "GET", "/go?to="+to, "")
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != want {
			t.Errorf("to=%s: %d %q", to, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestSecureHeadersAndHealth(t *testing.T) {
	a := newApp(t, cfg(), Options{})
	w := do(a, "GET", "/healthz", "")
	if w.Code != 200 || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Content-Security-Policy") == "" {
		t.Errorf("headers: %d %v", w.Code, w.Header())
	}
	if w.Header().Get("Strict-Transport-Security") != "" {
		t.Error("no HSTS outside production")
	}
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestDebugInProductionIsWarned(t *testing.T) {
	var logs strings.Builder
	c := cfg()
	c.Env, c.Key, c.Debug = "production", "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", true
	// Debug in production is refused at startup...
	if _, err := New(c, Options{Logger: discard()}); err == nil || !strings.Contains(err.Error(), "ARV-CFG-008") {
		t.Fatalf("APP_DEBUG=true in production must stop the app: %v", err)
	}
	// ...unless asked for on purpose, and then it is still warned about.
	t.Setenv("APP_DEBUG_IN_PRODUCTION", "true")
	newApp(t, c, Options{Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	if !strings.Contains(logs.String(), "APP_DEBUG=true in production") {
		t.Fatal("no warning for APP_DEBUG in production")
	}
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_KEY", c.Key)
	t.Setenv("APP_DEBUG", "")
	loaded, err := config.Load()
	if err != nil || loaded.Debug {
		t.Fatalf("debug must be off in production unless asked: %v %v", loaded.Debug, err)
	}
}
