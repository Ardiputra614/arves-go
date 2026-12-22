package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/arvestest"
	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/seed"
	"github.com/Ardiputra614/arves-go/foundation"
)

func setup(t *testing.T) (*foundation.App, *arvestest.Client) {
	t.Helper()
	t.Setenv("DB_CONNECTION", "sqlite")
	t.Setenv("DB_DSN", "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	t.Setenv("APP_KEY", "base64:"+strings.Repeat("A", 43)+"=")
	t.Setenv("KATALOG_ADMIN_PASSWORD", "rahasia-tes-123")
	t.Setenv("LOG_LEVEL", "error")
	app, err := newApp()
	if err != nil {
		t.Fatal(err)
	}
	arvestest.RefreshDatabase(t, app.DB)
	if err := seed.Run(context.Background(), app.DB, "katalog"); err != nil {
		t.Fatal(err)
	}
	return app, arvestest.New(t, app.Handler())
}

func TestPublicPages(t *testing.T) {
	_, c := setup(t)
	home := c.Get("/").AssertOK().AssertSee("Kopi Susu Gula Aren", "<title>", `rel="canonical"`)
	if ck := home.Header.Get("Set-Cookie"); ck != "" {
		t.Errorf("a new visitor of a public page got a cookie: %s", ck)
	}
	c.Get("/?q=teh").AssertOK().AssertSee("Teh").AssertDontSee("Croissant")
	c.Get("/?kategori=roti").AssertOK().AssertSee("Croissant")
	c.Get("/").AssertSee("Berikutnya", "page=2").AssertDontSee("Sebelumnya")
	c.Get("/?page=2").AssertOK().AssertSee("Sebelumnya", "Halaman 2 dari 2")
	c.Get("/produk/kopi-susu-gula-aren").AssertOK().AssertSee("Rp", "KAT-001")
	c.Get("/assets/app.css").AssertOK()
	c.Get("/produk/tidak-ada").AssertStatus(404)
	c.Get("/sitemap.xml").AssertOK().AssertSee("/produk/kopi-susu-gula-aren")
	c.Get("/robots.txt").AssertOK().AssertSee("User-agent")
}

func TestAdminLoginAndPanel(t *testing.T) {
	_, c := setup(t)
	c.Get("/admin").AssertStatus(303)
	c.Get("/login").AssertOK()
	c.Post("/login", arvestest.Form{"email": "admin@katalog.test", "password": "salah-password"}).AssertStatus(303)
	c.Get("/admin").AssertStatus(303)
	c.Post("/login", arvestest.Form{"email": "admin@katalog.test", "password": "rahasia-tes-123"}).AssertRedirect("/admin")
	c.Get("/admin").AssertOK().AssertSee("Produk")
	c.Get("/admin/products?q=KAT-001").AssertOK().AssertSee("KAT-001", "Kopi Susu Gula Aren")
	c.Get("/admin/products/create").AssertOK().AssertSee("Camilan", "Roti")
}

func TestBulkAPI(t *testing.T) {
	app, c := setup(t)
	ctx := context.Background()
	// Without a token a browser-style post is stopped by CSRF; a wrong token gets 401.
	c.JSON("POST", "/api/v1/products/bulk", []map[string]any{{"sku": "X"}}).AssertStatus(419)
	bad := arvestest.New(t, app.Handler())
	bad.Headers["Authorization"] = "Bearer salah"
	bad.JSON("POST", "/api/v1/products/bulk", []map[string]any{{"sku": "X"}}).AssertStatus(401)

	token, err := auth.IssueToken(ctx, app.DB, 1, "tes", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	api := arvestest.New(t, app.Handler())
	api.Headers["Authorization"] = "Bearer " + token
	rows := []map[string]any{
		{"sku": "BLK-1", "name": "Kopi Joss", "price": 12000, "stock": 5, "category_id": 1},
		{"sku": "BLK-2", "name": "Teh Poci", "price": 15000, "stock": 0, "category_id": 2},
		{"sku": "BLK-3", "name": "", "price": 1, "category_id": 1},
		{"sku": "KAT-001", "name": "Kopi Susu Gula Aren Besar", "price": 30000, "stock": 9, "category_id": 1},
	}
	res := api.JSON("POST", "/api/v1/products/bulk", rows).AssertOK()
	if !strings.Contains(res.Body, `"saved":3`) {
		t.Fatalf("want 3 saved, got %s", res.Body)
	}
	p, err := database.For[Product](app.DB).Where("sku", "KAT-001").First(ctx)
	if err != nil || p.Price != 30000 {
		t.Fatalf("upsert did not update KAT-001: %+v %v", p, err)
	}
	api.Get("/api/v1/products").AssertOK().AssertSee("Kopi Joss")
}
