package foundation

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Ardiputra614/arves-go/web"
)

// {{arves_navigate}} prints tags whose files the app serves itself, so the
// default CSP (own site only) allows them.
func TestNavigateTagsAndFiles(t *testing.T) {
	a := newApp(t, cfg(), Options{
		Views:  fstest.MapFS{"home.html": {Data: []byte("{{/* layout: none */}}<head>{{arves_navigate}}</head>")}},
		Public: fstest.MapFS{"app.css": {Data: []byte("body{}")}},
	})
	a.Router.Get("/", func(c *web.Context) error { return c.View("home", nil) })
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	page := get("/").Body.String()
	urls := regexp.MustCompile(`/assets/_arves/navigate\.(css|js)\?v=[0-9a-f]{12}`).FindAllString(page, -1)
	if len(urls) != 2 {
		t.Fatalf("tags: %q", page)
	}
	for _, u := range urls {
		w := get(u)
		if w.Code != 200 || w.Body.Len() == 0 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Fatalf("%s: %d %v", u, w.Code, w.Header())
		}
		if len(w.Result().Cookies()) != 0 {
			t.Fatalf("%s sets a cookie", u)
		}
	}
	// An old version in the URL is still served, but not cached for a year.
	if w := get("/assets/_arves/navigate.js?v=lama"); w.Code != 200 || strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("old version: %d %v", w.Code, w.Header())
	}
	if w := get("/assets/_arves/lain.js"); w.Code != 404 {
		t.Fatalf("unknown file: %d", w.Code)
	}
	// The app's own public files are still served next to them.
	if w := get("/assets/app.css"); w.Code != 200 || w.Body.String() != "body{}" {
		t.Fatalf("public file: %d %q", w.Code, w.Body.String())
	}
}
