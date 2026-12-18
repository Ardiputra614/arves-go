package foundation

import (
	"net/http/httptest"
	"testing"

	"github.com/Ardiputra614/arves-go/web"
)

func BenchmarkPageRender(b *testing.B) {
	a := newBenchApp(b)
	a.Router.Get("/", func(c *web.Context) error { return c.View("home", web.Map{"Name": "Ardi"}) })
	a.Router.Get("/p/{id}", func(c *web.Context) error { return nil }).Name("show")
	req := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		a.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}
}

func BenchmarkJSON(b *testing.B) {
	a := newBenchApp(b)
	a.Router.Get("/api/{id}", func(c *web.Context) error { return c.JSON(200, web.Map{"id": c.Param("id")}) })
	req := httptest.NewRequest("GET", "/api/7", nil)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		a.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}
}

func newBenchApp(b *testing.B) *App {
	c := cfg()
	c.Debug = false
	c.Env = "production"
	c.Key = "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	a, err := New(c, Options{Views: views, Logger: discard()})
	if err != nil {
		b.Fatal(err)
	}
	return a
}
