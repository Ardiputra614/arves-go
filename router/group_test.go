package router_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/web"
)

func say(s string) web.Handler {
	return func(c *web.Context) error { return c.Text(200, s) }
}

func deny(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) })
}

func mark(name string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("X-Group", name)
			next.ServeHTTP(w, r)
		})
	}
}

// Two groups may share a prefix; the middleware of one never leaks into, or
// is lost from, the other.
func TestGroupsWithTheSamePrefix(t *testing.T) {
	r := router.New(&web.Kernel{})
	r.Group("/admin", func(g *router.Router) {
		g.Use(deny)
		g.Get("/", say("panel"))
		g.Get("/{slug}/create", say("create"))
		g.Get("/shared", say("first"))
	})
	r.Group("/admin", func(g *router.Router) {
		g.Use(mark("own"))
		g.Get("/login", say("login")).Name("admin.login")
		g.Post("/login", say("signed in"))
		g.Static("/pics", fstest.MapFS{"a.txt": {Data: []byte("pic")}})
		g.Group("/deep", func(d *router.Router) { d.Get("/", say("deep root")); d.Get("/x", say("deep")) })
		g.Group("/deep", func(d *router.Router) { d.Use(deny); d.Get("/y", say("deep2")) })
		g.Group("", func(d *router.Router) { d.Use(mark("inner")); d.Get("/inner", say("inner")) })
	})
	for _, tt := range []struct {
		method, path string
		code         int
		body, groups string
	}{
		{"GET", "/admin", 403, "", ""},
		{"GET", "/admin/topics/create", 403, "", ""},
		{"GET", "/admin/shared", 403, "", ""},
		{"GET", "/admin/login", 200, "login", "own"},
		{"HEAD", "/admin/login", 200, "login", "own"},
		{"POST", "/admin/login", 200, "signed in", "own"},
		{"GET", "/admin/pics/a.txt", 200, "pic", "own"},
		{"GET", "/admin/deep", 200, "deep root", "own"},
		{"GET", "/admin/deep/x", 200, "deep", "own"},
		{"GET", "/admin/deep/y", 403, "", "own"},
		{"GET", "/admin/inner", 200, "inner", "own,inner"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(tt.method, tt.path, nil))
		groups := ""
		for i, g := range w.Header().Values("X-Group") {
			if i > 0 {
				groups += ","
			}
			groups += g
		}
		if w.Code != tt.code || w.Body.String() != tt.body || groups != tt.groups {
			t.Errorf("%s %s = %d %q groups %q", tt.method, tt.path, w.Code, w.Body.String(), groups)
		}
	}
	if u, err := r.URL("admin.login"); err != nil || u != "/admin/login" {
		t.Fatal(u, err)
	}
	if got := r.Routes()[3].Pattern; got != "/admin/login" {
		t.Fatal(got)
	}
}
