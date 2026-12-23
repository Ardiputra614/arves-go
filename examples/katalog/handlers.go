package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/backup"
	"github.com/Ardiputra614/arves-go/cache"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/panel"
	"github.com/Ardiputra614/arves-go/realtime"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/seo"
	"github.com/Ardiputra614/arves-go/validate"
	"github.com/Ardiputra614/arves-go/web"
)

func routes(app *foundation.App) {
	r := app.Router
	h := &handlers{app: app}
	r.Get("/", h.home).Name("home")
	r.Get("/produk/{slug}", h.show).Name("product")
	r.Get("/sitemap.xml", web.Handler(func(c *web.Context) error {
		seo.Sitemap(h.sitemap)(c.Response, c.Request)
		return nil
	}))
	r.Get("/robots.txt", web.Handler(func(c *web.Context) error {
		seo.Robots(app.Config.IsProduction(), app.Config.URL+"/sitemap.xml", "/admin")(c.Response, c.Request)
		return nil
	}))
	// Who may listen to what. private-* and presence-* channels would get
	// their own rules here; anything not listed is refused.
	allow := realtime.Channels{"products": realtime.Public, "categories": realtime.Public}.Allow
	r.Get("/realtime", app.Hub.Handler(allow))                              // SSE
	r.Get("/ws", app.Hub.WebSocket(allow, realtime.WSOptions{})).Name("ws") // WebSocket, used by public/js/arves.js
	// Every write to these tables is pushed to both, without Publish calls.
	app.Hub.BroadcastChanges(app.DB, "products", "categories")

	r.Group("", func(g *router.Router) {
		g.Use(auth.Guest("/admin"), middleware.RateLimit(10, time.Minute, nil))
		g.Get("/login", h.loginForm).Name("login")
		g.Post("/login", h.login)
	})
	r.Post("/logout", h.logout).Name("logout")

	// JSON API: GET is public, writes need an API token.
	r.Group("/api/v1", func(g *router.Router) {
		g.Get("/products", h.apiList).Name("api.products")
		g.Group("", func(w *router.Router) {
			w.Use(auth.Bearer(app.DB), auth.Required(""))
			w.Post("/products/bulk", h.apiBulk).Name("api.products.bulk")
		})
	})
}

type handlers struct{ app *foundation.App }

func (h *handlers) products() *database.Query[Product] { return database.For[Product](h.app.DB) }

type homeStats struct {
	Products   int64
	Categories int64
}

func (h *handlers) home(c *web.Context) error {
	ctx := c.Context()
	q := h.products().Where("status", "aktif").With("Category")
	search := strings.TrimSpace(c.Query("q"))
	if search != "" {
		q = q.WhereContains(search, "name")
	}
	cat := c.Query("kategori")
	categories, err := database.For[Category](h.app.DB).OrderBy("name").Get(ctx)
	if err != nil {
		return err
	}
	for _, k := range categories {
		if k.Slug == cat {
			q = q.Where("category_id", k.ID)
		}
	}
	page, _ := strconv.Atoi(c.Query("page"))
	list, err := q.OrderBy("name").Paginate(ctx, page, 12)
	if err != nil {
		return err
	}
	stats, err := cache.Remember(ctx, h.app.Cache, "home:stats", 5*time.Minute, func() (homeStats, error) {
		p, err := h.products().Count(ctx)
		if err != nil {
			return homeStats{}, err
		}
		k, err := database.For[Category](h.app.DB).Count(ctx)
		return homeStats{p, k}, err
	})
	if err != nil {
		return err
	}
	return c.View("home", web.Map{
		"Title": "Katalog", "Products": list.Items, "Page": list.Page, "LastPage": list.LastPage,
		"PrevURL": pageURL(cat, search, list.Page-1), "NextURL": pageURL(cat, search, list.Page+1),
		"Categories": categories, "Active": cat, "Q": search, "Stats": stats,
		"Public": true, // no form here: no CSRF tag, so no cookie for new visitors
		"SEO":    seo.Meta{Title: "Katalog produk", Description: "Kopi, teh, roti dan camilan pilihan, dibuat segar setiap hari.", Canonical: h.app.Config.URL + "/"},
	})
}

// pageURL keeps the search and category when moving between pages.
func pageURL(cat, q string, page int) string {
	v := url.Values{}
	if cat != "" {
		v.Set("kategori", cat)
	}
	if q != "" {
		v.Set("q", q)
	}
	v.Set("page", strconv.Itoa(page))
	return "/?" + v.Encode()
}

func (h *handlers) show(c *web.Context) error {
	p, err := h.products().Where("slug", c.Param("slug")).With("Category").First(c.Context())
	if database.IsNotFound(err) {
		return web.Abort(http.StatusNotFound, "produk tidak ditemukan")
	}
	if err != nil {
		return err
	}
	return c.View("product", web.Map{
		"Title": p.Name, "Product": p, "Public": true,
		"SEO": seo.Meta{Title: p.Name + " · Katalog", Description: p.Description, Canonical: h.app.Config.URL + "/produk/" + p.Slug, Type: "product"},
	})
}

func (h *handlers) sitemap(r *http.Request) ([]seo.URL, error) {
	urls := []seo.URL{{Loc: h.app.Config.URL + "/", ChangeFreq: "daily", Priority: "1.0"}}
	err := h.products().Where("status", "aktif").Chunk(r.Context(), 500, func(ps []Product) error {
		for _, p := range ps {
			t := p.UpdatedAt
			urls = append(urls, seo.URL{Loc: h.app.Config.URL + "/produk/" + p.Slug, LastMod: &t})
		}
		return nil
	})
	return urls, err
}

// ---- login ----

// loginGuard stops password guessing per account, from any number of addresses.
var loginGuard = auth.NewGuard(auth.GuardOptions{})

type loginForm struct {
	Email    string `form:"email" validate:"required,email"`
	Password string `form:"password" validate:"required"`
}

func (h *handlers) loginForm(c *web.Context) error {
	return c.View("login", web.Map{"Title": "Masuk", "SEO": seo.Meta{Title: "Masuk", NoIndex: true}})
}

func (h *handlers) login(c *web.Context) error {
	var f loginForm
	if err := c.Validate(&f); err != nil {
		return err
	}
	if wait := loginGuard.Allow(c, f.Email); wait > 0 {
		e := validate.Errors{}
		e.Add("email", auth.TooManyTries(wait))
		return e
	}
	u, err := database.For[User](h.app.DB).Where("email", strings.ToLower(f.Email)).First(c.Context())
	hash := auth.DummyHash
	if err == nil {
		hash = u.Password
	} else if !database.IsNotFound(err) {
		return err
	}
	if !auth.Check(hash, f.Password) || err != nil {
		e := validate.Errors{}
		e.Add("email", "email atau password salah")
		return e
	}
	loginGuard.Passed(c, f.Email)
	auth.Login(c, u.ID)
	return c.Redirect("/admin")
}

func (h *handlers) logout(c *web.Context) error {
	auth.Logout(c)
	return c.Redirect("/")
}

// ---- API ----

func (h *handlers) apiList(c *web.Context) error {
	after, _ := strconv.ParseInt(c.Query("after"), 10, 64)
	items, next, err := h.products().Where("status", "aktif").With("Category").CursorPaginate(c.Context(), after, 50)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, web.Map{"data": items, "next": next})
}

// apiBulk saves many products in one request and reports rows that failed.
// POST /api/v1/products/bulk with a JSON array.
func (h *handlers) apiBulk(c *web.Context) error {
	var rows []Product
	if err := c.Bind(&rows); err != nil {
		return err
	}
	cats := map[int64]bool{}
	all, err := database.For[Category](h.app.DB).Select("id").Get(c.Context())
	if err != nil {
		return err
	}
	for _, k := range all {
		cats[k.ID] = true
	}
	check := func(i int, p Product) error {
		switch {
		case strings.TrimSpace(p.Name) == "":
			return errors.New("name is required")
		case p.SKU == "":
			return errors.New("sku is required")
		case p.Price < 0:
			return errors.New("price may not be negative")
		case !cats[p.CategoryID]:
			return fmt.Errorf("category %d does not exist", p.CategoryID)
		}
		return nil
	}
	for i := range rows {
		if rows[i].Slug == "" {
			rows[i].Slug = slugify(rows[i].Name)
		}
		if rows[i].Status == "" {
			rows[i].Status = "aktif"
		}
	}
	report, err := database.Bulk(c.Context(), h.app.DB, rows, check, database.BulkOptions{
		Unique: []string{"sku"}, Update: []string{"name", "slug", "price", "stock", "status", "description", "category_id"},
	})
	if err != nil {
		return err
	}
	cache.Forget(c.Context(), h.app.Cache, "home:stats")
	return c.JSON(http.StatusOK, report)
}

// ---- admin panel ----

func adminPanel(app *foundation.App) {
	auth.Define("panel.access", panel.AllowIDs(envOr("PANEL_ADMIN_IDS", "1")))
	p := panel.New(app, panel.Config{Title: "Katalog", Activity: true})
	p.AddStat(panel.Stat{Label: "Produk aktif", Icon: "package", Value: func(ctx context.Context) (string, error) {
		n, err := database.For[Product](app.DB).Where("status", "aktif").Count(ctx)
		return strconv.FormatInt(n, 10), err
	}})
	p.AddStat(panel.Stat{Label: "Stok habis", Icon: "inbox", Value: func(ctx context.Context) (string, error) {
		n, err := database.For[Product](app.DB).Where("stock", 0).Count(ctx)
		return strconv.FormatInt(n, 10), err
	}})
	p.AddStat(panel.Stat{Label: "Kategori", Icon: "folder", Value: func(ctx context.Context) (string, error) {
		n, err := database.For[Category](app.DB).Count(ctx)
		return strconv.FormatInt(n, 10), err
	}})
	p.AddChart(panel.Chart{Label: "Produk per kategori", Data: func(ctx context.Context) ([]panel.Point, error) {
		cats, err := database.For[Category](app.DB).With("Products").OrderBy("name").Get(ctx)
		var pts []panel.Point
		for _, k := range cats {
			pts = append(pts, panel.Point{Label: k.Name, Value: float64(len(k.Products))})
		}
		return pts, err
	}})
	categoryChoices := func() []panel.Option {
		var out []panel.Option
		cats, err := database.For[Category](app.DB).OrderBy("name").Get(context.Background())
		if err != nil {
			app.Logger.Error("panel: load categories", "err", err)
		}
		for _, k := range cats {
			out = append(out, panel.Option{Value: strconv.FormatInt(k.ID, 10), Label: k.Name})
		}
		return out
	}
	panel.Add(p, panel.Resource[Product]{
		Label: "Produk", Icon: "package",
		Table: []*panel.Column{
			panel.Text("name").Label("Nama").Searchable().Sortable(),
			panel.Text("sku").Label("SKU").Searchable(),
			panel.Money("price").Label("Harga").Sortable(),
			panel.Text("stock").Label("Stok").Sortable(),
			panel.Badge("status"),
		},
		Filters: []*panel.Filter{panel.SelectFilter("status", "aktif", "draf", "habis")},
		Form: []*panel.Field{
			panel.TextInput("name").Label("Nama").Required().Max(160),
			panel.TextInput("slug").Label("Slug").Required().Max(180).Help("Bagian URL, misalnya kopi-susu"),
			panel.TextInput("sku").Label("SKU").Required().Max(40),
			panel.Select("category_id").Label("Kategori").OptionsFrom(categoryChoices).Required(),
			panel.MoneyInput("price").Label("Harga").Required().Min(0),
			panel.NumberInput("stock").Label("Stok").Min(0),
			panel.Select("status", "aktif", "draf", "habis").Required(),
			panel.Textarea("description").Label("Deskripsi"),
		},
	})
	panel.Add(p, panel.Resource[Category]{
		Label: "Kategori", Singular: "Kategori", Icon: "folder",
		Table: []*panel.Column{panel.Text("name").Label("Nama").Searchable().Sortable(), panel.Text("slug")},
		Form:  []*panel.Field{panel.TextInput("name").Label("Nama").Required().Max(80), panel.TextInput("slug").Required().Max(80)},
	})
	p.Mount()
}

// ---- scheduled tasks: go run . schedule:work ----

func schedule(app *foundation.App) {
	app.Schedule.Call("backup harian", func(ctx context.Context) error {
		_, err := backup.Run(ctx, app.DB, backup.Options{Keep: 7})
		return err
	}).DailyAt("02:30")
	app.Schedule.Call("tandai stok habis", func(ctx context.Context) error {
		_, err := database.For[Product](app.DB).Where("stock", 0).Where("status", "aktif").
			Update(ctx, map[string]any{"status": "habis"})
		return err
	}).Hourly()
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(getenv(k)); v != "" {
		return v
	}
	return def
}
