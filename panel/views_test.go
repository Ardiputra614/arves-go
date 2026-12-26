package panel_test

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"testing"
	"testing/fstest"

	"github.com/Ardiputra614/arves-go/arvestest"
	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/panel"
	"github.com/Ardiputra614/arves-go/web"
)

// An app can put the panel pages inside its own layout.
func TestPanelOwnLayout(t *testing.T) {
	sqldb, _ := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { sqldb.Close() })
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("main", sqldb, d)
	if _, err := migrate.Up(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	cfg := config.App{Name: "Toko Arve", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "en", Timezone: "UTC", Port: 8080, Debug: true}
	app, err := foundation.New(cfg, foundation.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	app.DB = db
	auth.Define("panel.access", func(c *web.Context, uid int64, _ any) bool { return uid == 1 })
	app.Router.Get("/login", func(c *web.Context) error { auth.Login(c, 1); return c.Text(200, "ok") })
	p := panel.New(app, panel.Config{
		Views: fstest.MapFS{
			"layouts/app.html":     {Data: []byte(`<main id="punyaku">{{template "components/nama" .App}} {{range .Nav}}[{{.Label}}]{{end}} {{template "content" .}}</main>`)},
			"components/nama.html": {Data: []byte(`<b>{{.Nama}}</b>`)},
		},
		Data: func(*web.Context) (any, error) { return struct{ Nama string }{"Budi"}, nil },
	})
	panel.Add(p, panel.Resource[Product]{Label: "Produk", Table: []*panel.Column{panel.Text("name")}, Form: []*panel.Field{panel.TextInput("name")}})
	p.Mount()
	c := arvestest.New(t, app.Handler())
	c.Get("/login")
	// Halaman daftar memakai layout app; halaman yang tidak diganti tetap bawaan.
	c.Get("/admin/products").AssertOK().AssertSee(`<main id="punyaku"><b>Budi</b>`, "[Produk]", "Tambah")
	c.Get("/admin/products/create").AssertOK().AssertSee(`<main id="punyaku">`, `name="name"`)
}
