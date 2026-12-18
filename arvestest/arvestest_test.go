package arvestest_test

import (
	"io"
	"log/slog"
	"testing"
	"testing/fstest"

	"github.com/Ardiputra614/arves-go/arvestest"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/web"
)

func TestClientFlow(t *testing.T) {
	cfg := config.App{Name: "T", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "en", Timezone: "UTC", Port: 8080}
	views := fstest.MapFS{"home.html": {Data: []byte(`{{/* layout: none */}}<form>{{csrf_field .}}</form>{{with flash . "ok"}}<p>{{.}}</p>{{end}}`)}}
	app, err := foundation.New(cfg, foundation.Options{Views: views, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	app.Router.Get("/", func(c *web.Context) error { return c.View("home", nil) })
	app.Router.Post("/save", func(c *web.Context) error {
		c.Session().Flash("ok", "saved "+c.Form("name"))
		return c.Redirect("/")
	})
	app.Router.Get("/api", func(c *web.Context) error { return c.JSON(200, web.Map{"n": 1}) })

	c := arvestest.New(t, app.Handler())
	c.Get("/").AssertOK()
	c.Post("/save", arvestest.Form{"name": "kopi"}).AssertRedirect("/")
	c.Get("/").AssertSee("<p>saved kopi</p>")
	var out map[string]int
	c.Get("/api").AssertOK().AssertJSON(&out)
	if out["n"] != 1 {
		t.Error("json")
	}
	c.Get("/missing").AssertStatus(404)
}
