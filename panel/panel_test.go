package panel_test

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/arvestest"
	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/panel"
	"github.com/Ardiputra614/arves-go/web"
)

type Product struct {
	database.Model
	database.SoftDeletes
	Name   string `db:"name"`
	Price  int64  `db:"price"`
	Status string `db:"status"`
	Active bool   `db:"active"`
}

func init() {
	panel.RegisterMigrations()
	migrate.Register("2026_01_01_000001_create_products", func(s *migrate.Schema) error {
		return s.Create("products", func(t *migrate.Table) {
			t.ID()
			t.String("name")
			t.BigInteger("price").Default(0)
			t.String("status", 20).Default("draf")
			t.Boolean("active").Default(false)
			t.Timestamps()
			t.SoftDeletes()
		})
	}, func(s *migrate.Schema) error { return s.Drop("products") })
}

func setup(t *testing.T, editors bool) (*arvestest.Client, *database.DB) {
	t.Helper()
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
	if editors {
		auth.Define("products.delete", func(c *web.Context, uid int64, _ any) bool { return false })
	}
	app.Router.Get("/login", func(c *web.Context) error { auth.Login(c, 1); return c.Text(200, "ok") })
	app.Router.Get("/login-as-2", func(c *web.Context) error { auth.Login(c, 2); return c.Text(200, "ok") })
	p := panel.New(app, panel.Config{Activity: true})
	p.AddStat(panel.Stat{Label: "Produk", Icon: "package", Value: func(ctx context.Context) (string, error) {
		n, err := database.For[Product](db).Count(ctx)
		return itoa(n), err
	}})
	p.AddChart(panel.Chart{Label: "Penjualan", Data: func(ctx context.Context) ([]panel.Point, error) {
		return []panel.Point{{"Sen", 3}, {"Sel", 5}}, nil
	}})
	panel.Add(p, panel.Resource[Product]{
		Label: "Produk", Icon: "package",
		Table:   []*panel.Column{panel.Text("name").Label("Nama").Searchable().Sortable(), panel.Money("price").Label("Harga").Sortable(), panel.Badge("status")},
		Filters: []*panel.Filter{panel.SelectFilter("status", "aktif", "draf")},
		Form: []*panel.Field{
			panel.TextInput("name").Label("Nama").Required().Max(20),
			panel.MoneyInput("price").Label("Harga").Required().Min(0),
			panel.Select("status", "aktif", "draf").Required(),
			panel.Toggle("active"),
		},
	})
	p.Mount()
	c := arvestest.New(t, app.Handler())
	return c, db
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestPanelNeedsLoginAndGate(t *testing.T) {
	c, _ := setup(t, false)
	c.Get("/admin").AssertRedirect("/login")
	c.Get("/login-as-2")
	c.Get("/admin").AssertStatus(http.StatusForbidden)
	c.Get("/login")
	c.Get("/admin").AssertOK().AssertSee("Dasbor", "Penjualan", "Produk", "panel.css", "Ctrl K")
}

func TestPanelCRUD(t *testing.T) {
	c, db := setup(t, false)
	c.Get("/login")
	c.Get("/admin/products/create").AssertOK().AssertSee("Tambah produk")
	c.Post("/admin/products", arvestest.Form{"name": "", "price": "abc", "status": "x"}).
		AssertStatus(422).AssertSee("wajib diisi", "harus angka", "pilihan tidak dikenal")
	c.Post("/admin/products", arvestest.Form{"name": "Kopi Susu", "price": "18.000", "status": "aktif", "active": "1"}).AssertRedirect("/admin/products")
	c.Post("/admin/products", arvestest.Form{"name": "=HYPERLINK(1)", "price": "5000", "status": "draf"}).AssertRedirect("/admin/products")
	c.Get("/admin/products").AssertOK().AssertSee("Produk disimpan", "Kopi Susu", "Rp18.000", "b-aktif")
	p, _ := database.For[Product](db).Where("name", "Kopi Susu").First(context.Background())
	if p.Price != 18000 || !p.Active {
		t.Fatalf("saved: %+v", p)
	}
	c.Get("/admin/products?q=kopi").AssertSee("Kopi Susu").AssertDontSee("HYPERLINK")
	c.Post("/admin/products", arvestest.Form{"name": "Diskon 50%_off", "price": "1000", "status": "draf"}).AssertRedirect("/admin/products")
	c.Get("/admin/products?q=50%25_").AssertSee("Diskon 50%_off").AssertDontSee("Kopi Susu")
	c.Get("/admin/products?q=%25").AssertSee("Diskon 50%_off").AssertDontSee("Kopi Susu", "HYPERLINK")
	c.Get("/admin/products?q=_").AssertSee("Diskon 50%_off").AssertDontSee("Kopi Susu")
	c.Get("/admin/products?f_status=draf").AssertSee("HYPERLINK").AssertDontSee("Kopi Susu")
	c.Get("/admin/products?sort=price&dir=asc").AssertOK()
	csv := c.Get("/admin/products/export.csv").AssertOK().Body
	if !strings.Contains(csv, "'=HYPERLINK(1)") || !strings.Contains(csv, "Kopi Susu") {
		t.Errorf("csv: %s", csv)
	}
	c.Get("/admin/products/" + itoa(p.ID) + "/edit").AssertOK().AssertSee(`value="Kopi Susu"`)
	c.Post("/admin/products/"+itoa(p.ID), arvestest.Form{"name": "Kopi Gula Aren", "price": "20000", "status": "aktif", "active": ""}).AssertRedirect("/admin/products")
	p, _ = database.For[Product](db).Find(context.Background(), p.ID)
	if p.Name != "Kopi Gula Aren" || p.Active {
		t.Fatalf("updated: %+v", p)
	}
	c.Post("/admin/products/"+itoa(p.ID)+"/delete", nil).AssertRedirect("/admin/products")
	c.Get("/admin/products").AssertSee("Bisa dipulihkan").AssertDontSee("Kopi Gula Aren")
	c.Get("/admin/products?trashed=only").AssertSee("Kopi Gula Aren", "Pulihkan", "Hapus permanen")
	c.Post("/admin/products/"+itoa(p.ID)+"/restore", nil).AssertRedirect("/admin/products")
	c.Get("/admin/products").AssertSee("Kopi Gula Aren")
	c.Post("/admin/products/bulk-delete", arvestest.Form{"ids": itoa(p.ID)}).AssertRedirect("/admin/products")
	c.Post("/admin/products/"+itoa(p.ID)+"/force-delete", nil).AssertRedirect("/admin/products?trashed=only")
	if n, _ := database.For[Product](db).WithTrashed().Count(context.Background()); n != 2 {
		t.Errorf("rows left = %d", n)
	}
	c.Get("/admin").AssertSee("force-delete", "Aktivitas terbaru")
}

func TestPanelResourcePermission(t *testing.T) {
	c, db := setup(t, true)
	c.Get("/login")
	c.Get("/admin/products")
	c.Post("/admin/products", arvestest.Form{"name": "Teh", "price": "1", "status": "aktif"}).AssertRedirect("/admin/products")
	p, _ := database.For[Product](db).First(context.Background())
	c.Get("/admin/products").AssertDontSee("Hapus</button>")
	c.Post("/admin/products/"+itoa(p.ID)+"/delete", nil).AssertStatus(403)
}
