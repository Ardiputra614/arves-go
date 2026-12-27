// Package panel is ARVES Panel: a modern admin panel made from short
// resource definitions, like Filament.
//
//	p := panel.New(app, panel.Config{Title: "Toko Arve"})
//	panel.Add(p, panel.Resource[models.Product]{
//	    Label: "Produk", Icon: "package",
//	    Table:   []*panel.Column{panel.Text("name").Label("Nama").Searchable().Sortable(), panel.Money("price").Sortable()},
//	    Filters: []*panel.Filter{panel.SelectFilter("status", "aktif", "draf")},
//	    Form:    []*panel.Field{panel.TextInput("name").Required().Max(120), panel.MoneyInput("price").Required().Min(0)},
//	})
//	p.Mount()   // at /admin
//
// Access needs a logged-in user and the gate rule "panel.access":
//
//	auth.Define("panel.access", func(c *web.Context, uid int64, _ any) bool { return isAdmin(uid) })
//
// Per resource, rules named "<slug>.view", "<slug>.create", "<slug>.update"
// and "<slug>.delete" are checked when they are defined. An action without a
// rule is open to every panel user, and the log names such actions once. Set
// Config.Strict to refuse them instead.
package panel

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/storage"
	"github.com/Ardiputra614/arves-go/view"
	"github.com/Ardiputra614/arves-go/web"
)

//go:embed views assets
var files embed.FS

// Config changes the panel.
type Config struct {
	Title     string // shown in the sidebar; default APP_NAME
	Path      string // default "/admin"
	LoginPath string // where guests go; default "/login"
	Accent    string // indigo (default), blue, teal or rose
	Activity  bool   // record create, update and delete in panel_activities (see RegisterMigrations)
	Strict    bool   // refuse actions without a rule, such as "products.delete"; use it when panel users differ in rights
	// Disk keeps the files of FileInput and ImageInput. The default is the
	// private folder storage/uploads, which only panel users can open. Use
	// storage.Local{Root: "public/uploads", BaseURL: "/uploads"} or S3 for
	// files that visitors must see.
	Disk storage.Disk
	// LogoutPath is where the Keluar button posts to; default "/logout".
	LogoutPath string
	// Home is your own dashboard, for example "/admin/ringkasan". The panel
	// then sends its first page there and shows no dashboard of its own.
	Home string
	// Changed runs after every change made in the panel, for example to empty
	// a cache of what the public pages show.
	Changed func(ctx context.Context) error
	// Account adds a page where users change their own password and turn on
	// two-factor login.
	Account *Account
	// Notices are shown on top of the dashboard, such as settings that still
	// need filling in.
	Notices func(c *web.Context) ([]Notice, error)
	// Views replaces panel pages with your own files, so the panel can look like
	// the rest of your admin. A file here wins over the built-in one with the
	// same name, such as "layouts/app.html"; "components/*.html" may be added.
	Views fs.FS
	// Data is given to every panel page as .App, for what your own layout shows,
	// such as the name of the user.
	Data func(c *web.Context) (any, error)
}

// Notice is a message on the dashboard with an optional link.
type Notice struct{ Title, Text, Href, Action string }

// Stat is a number card on the dashboard.
type Stat struct {
	Label string
	Icon  string
	Value func(ctx context.Context) (string, error)
	Note  func(ctx context.Context) (string, error) // optional small line under the value
}

// Point is one bar of a dashboard chart.
type Point struct {
	Label string
	Value float64
}

// Chart is a bar chart on the dashboard.
type Chart struct {
	Label string
	Data  func(ctx context.Context) ([]Point, error)
}

// Panel holds resources and dashboard widgets.
type Panel struct {
	App       *foundation.App
	cfg       Config
	resources []resource
	stats     []Stat
	charts    []Chart
	views     *view.Engine
	disk      storage.Disk
	warnOnce  sync.Once
}

type resource interface {
	info() resInfo
	mount(g *router.Router, p *Panel)
}

type resInfo struct {
	Slug, Label, Singular, Icon string
	NoCreate                    bool
	Href, Ability               string // links only
}

// New makes a panel for app.
func New(app *foundation.App, cfg Config) *Panel {
	if cfg.Title == "" {
		cfg.Title = app.Config.Name
	}
	if cfg.Path == "" {
		cfg.Path = "/admin"
	}
	if cfg.LoginPath == "" {
		cfg.LoginPath = "/login"
	}
	if cfg.LogoutPath == "" {
		cfg.LogoutPath = "/logout"
	}
	if cfg.Accent == "" {
		cfg.Accent = "indigo"
	}
	views, _ := fs.Sub(files, "views")
	if cfg.Views != nil {
		views = overlay{cfg.Views, views}
	}
	p := &Panel{App: app, cfg: cfg, disk: cfg.Disk}
	if p.disk == nil {
		p.disk = storage.Local{Root: "storage/uploads", BaseURL: cfg.Path + "/files"}
	}
	p.views = view.New(views, view.Options{
		Location: app.Config.Location(), Dir: "panel/views",
		Funcs: template.FuncMap{"icon": icon, "path": func() string { return cfg.Path }},
	})
	return p
}

// Link is a menu item that opens a page of your own.
type Link struct {
	Label, Href, Icon string
	// Ability hides the link from users who may not open the page; "" shows
	// it to everyone in the panel. The page itself must check as well.
	Ability string
}

// AddLink adds a page of your own to the menu, between the resources in the
// order they are added.
func (p *Panel) AddLink(l Link) { p.resources = append(p.resources, link(l)) }

type link Link

func (l link) info() resInfo {
	return resInfo{Label: l.Label, Icon: l.Icon, Href: l.Href, Ability: l.Ability, NoCreate: true}
}
func (l link) mount(*router.Router, *Panel) {}

// MenuItem is one item of the panel's menu.
type MenuItem struct {
	Href, Label, Icon string
	Active            bool
}

// Menu lists the items this user may open, so pages of your own can show the
// same menu as the panel.
func (p *Panel) Menu(c *web.Context) []MenuItem {
	home := p.cfg.Path
	if p.cfg.Home != "" {
		home = p.cfg.Home
	}
	items := []MenuItem{{Href: home, Label: "Dasbor", Icon: "dashboard"}}
	for _, r := range p.resources {
		i := r.info()
		if i.Href == "" {
			i.Href, i.Ability = p.cfg.Path+"/"+i.Slug, i.Slug+".view"
		}
		if i.Ability == "" || allowed(c, i.Ability) {
			items = append(items, MenuItem{Href: i.Href, Label: i.Label, Icon: i.Icon})
		}
	}
	if p.cfg.Account != nil {
		items = append(items, MenuItem{Href: p.cfg.Path + "/account", Label: "Akun", Icon: "user"})
	}
	// The longest match wins: /admin/blog/comments is not /admin/blog.
	on, path := -1, c.Request.URL.Path
	for i, it := range items {
		below := it.Href != p.cfg.Path && strings.HasPrefix(path, it.Href+"/")
		if (path == it.Href || below) && (on < 0 || len(it.Href) > len(items[on].Href)) {
			on = i
		}
	}
	if on >= 0 {
		items[on].Active = true
	}
	return items
}

// AddStat adds a number card to the dashboard.
func (p *Panel) AddStat(s Stat) { p.stats = append(p.stats, s) }

// AddChart adds a bar chart to the dashboard.
func (p *Panel) AddChart(c Chart) { p.charts = append(p.charts, c) }

// Mount registers the panel routes on the app router.
func (p *Panel) Mount() { p.MountOn(p.App.Router) }

func (p *Panel) changed(ctx context.Context) error {
	if p.cfg.Changed == nil {
		return nil
	}
	return p.cfg.Changed(ctx)
}

// MountOn registers the panel routes on r, a group with middleware the panel
// needs as well, such as auth.Track:
//
//	app.Router.Group("", func(r *router.Router) {
//	    r.Use(auth.Track(app.DB))
//	    p.MountOn(r)
//	})
func (p *Panel) MountOn(r *router.Router) {
	assets, _ := fs.Sub(files, "assets")
	r.Static(p.cfg.Path+"/assets", assets)
	r.Group(p.cfg.Path, func(g *router.Router) {
		g.Use(auth.Required(p.cfg.LoginPath), p.gate)
		g.Get("/", p.dashboard).Name("panel.dashboard")
		if p.cfg.Disk == nil {
			g.Get("/files/*", p.file)
		}
		if p.cfg.Account != nil {
			p.cfg.Account.mount(g, p)
		}
		for _, res := range p.resources {
			res.mount(g, p)
		}
	})
}

type strictKey struct{}

// gate allows only users that pass "panel.access".
func (p *Panel) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.cfg.Strict {
			r = r.WithContext(context.WithValue(r.Context(), strictKey{}, true))
		} else {
			p.warnOnce.Do(p.warnOpen) // now, because rules may be defined after Mount
		}
		c := web.NewContext(p.App.Kernel, w, r)
		if !auth.Can(c, "panel.access", nil) {
			msg := "403 you cannot open the admin panel"
			if !auth.Defined("panel.access") {
				msg += ` (define the "panel.access" rule with auth.Define)`
			}
			http.Error(w, msg, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func allowed(c *web.Context, ability string) bool {
	if !auth.Defined(ability) {
		return c.Request.Context().Value(strictKey{}) == nil
	}
	return auth.Can(c, ability, nil)
}

// warnOpen logs the actions that have no rule. A typo in a rule's name looks
// the same as no rule at all.
func (p *Panel) warnOpen() {
	var open []string
	for _, r := range p.resources {
		i := r.info()
		if i.Slug == "" {
			continue
		}
		actions := []string{"view", "create", "update", "delete"}
		if i.NoCreate {
			actions = []string{"view", "update"}
		}
		for _, a := range actions {
			if !auth.Defined(i.Slug + "." + a) {
				open = append(open, i.Slug+"."+a)
			}
		}
	}
	if len(open) > 0 && p.App.Logger != nil {
		p.App.Logger.Warn("panel: actions with no rule are open to every panel user; add auth.Define for them, or set panel.Config{Strict: true} to refuse them",
			"actions", strings.Join(open, " "))
	}
}

type paletteItem struct{ Href, Label, Icon string }

func (p *Panel) page(c *web.Context, name string, data web.Map) error {
	nav := p.Menu(c)
	var palette []paletteItem
	for _, it := range nav {
		palette = append(palette, paletteItem{it.Href, "Buka " + it.Label, it.Icon})
	}
	for _, r := range p.resources {
		if i := r.info(); !i.NoCreate && allowed(c, i.Slug+".view") && allowed(c, i.Slug+".create") {
			palette = append(palette, paletteItem{p.cfg.Path + "/" + i.Slug + "/create", "Tambah " + strings.ToLower(i.Singular), "plus"})
		}
	}
	data["Panel"] = p.cfg
	data["App"] = nil
	if p.cfg.Data != nil {
		app, err := p.cfg.Data(c)
		if err != nil {
			return err
		}
		data["App"] = app
	}
	data["Nav"] = nav
	data["Palette"] = palette
	data["CSRF"] = c.Session().Token
	data["Toast"] = ""
	if t, ok := c.Session().Flashed("panel_toast").(string); ok {
		data["Toast"] = t
	}
	if _, ok := data["Title"]; !ok {
		data["Title"] = p.cfg.Title
	}
	var b strings.Builder
	if err := p.views.Render(&b, name, data); err != nil {
		return err
	}
	c.SetHeader("Content-Type", "text/html; charset=utf-8")
	c.SetHeader("Cache-Control", "no-store")
	c.SetHeader("X-Robots-Tag", "noindex, nofollow")
	c.Response.WriteHeader(c.StatusCode())
	_, err := c.Response.Write([]byte(b.String()))
	return err
}

type statView struct{ Label, Icon, Value, Note string }

type bar struct {
	Label, Value      string
	X, Y, W, H, TextY float64
}

type chartView struct {
	Label string
	Bars  []bar
}

func (p *Panel) dashboard(c *web.Context) error {
	if p.cfg.Home != "" {
		return c.Redirect(p.cfg.Home)
	}
	ctx := c.Context()
	var stats []statView
	for _, s := range p.stats {
		v, err := s.Value(ctx)
		if err != nil {
			return err
		}
		sv := statView{Label: s.Label, Icon: s.Icon, Value: v}
		if s.Note != nil {
			sv.Note, _ = s.Note(ctx)
		}
		stats = append(stats, sv)
	}
	var charts []chartView
	for _, ch := range p.charts {
		pts, err := ch.Data(ctx)
		if err != nil {
			return err
		}
		charts = append(charts, chartView{Label: ch.Label, Bars: bars(pts)})
	}
	var acts []Activity
	if p.cfg.Activity && p.App.DB != nil {
		acts, _ = database.For[Activity](p.App.DB).OrderBy("-id").Limit(8).Get(ctx)
	}
	var notices []Notice
	if p.cfg.Account != nil {
		on, err := auth.TwoFactorOn(ctx, p.App.DB, auth.ID(c))
		if err != nil {
			return err
		}
		if !on {
			notices = append(notices, Notice{"Amankan akun ini", "Akun ini belum memakai verifikasi dua langkah, jadi siapa pun yang tahu password bisa masuk.", p.cfg.Path + "/account", "Nyalakan sekarang"})
		}
	}
	if p.cfg.Notices != nil {
		more, err := p.cfg.Notices(c)
		if err != nil {
			return err
		}
		notices = append(notices, more...)
	}
	return p.page(c, "dashboard", web.Map{"Title": "Dasbor", "Notices": notices, "ShowActivity": p.cfg.Activity, "Stats": stats, "Charts": charts, "Activity": acts})
}

// bars lays a chart out in a 600x220 SVG box.
func bars(pts []Point) []bar {
	if len(pts) == 0 {
		return nil
	}
	maxV := 0.0
	for _, pt := range pts {
		maxV = max(maxV, pt.Value)
	}
	if maxV == 0 {
		maxV = 1
	}
	slot := 600.0 / float64(len(pts))
	out := make([]bar, len(pts))
	for i, pt := range pts {
		h := pt.Value / maxV * 170
		out[i] = bar{
			Label: pt.Label, Value: trimFloat(pt.Value),
			X: float64(i)*slot + slot*0.18, W: slot * 0.64, H: h, Y: 190 - h, TextY: 186 - h,
		}
	}
	return out
}

func trimFloat(f float64) string {
	s := strings.TrimRight(strings.TrimRight(strconvF(f), "0"), ".")
	return s
}

// ---- activity log ----

// Activity is one recorded change made in the panel.
type Activity struct {
	ID        int64     `db:"id"`
	UserID    int64     `db:"user_id"`
	Action    string    `db:"action"`
	Resource  string    `db:"resource"`
	RecordID  int64     `db:"record_id"`
	CreatedAt time.Time `db:"created_at"`
}

// TableName is "panel_activities".
func (Activity) TableName() string { return "panel_activities" }

// When returns a short time for the list.
func (a Activity) When() string { return a.CreatedAt.Local().Format("02 Jan 15:04") }

// RegisterMigrations adds the panel_activities and panel_settings tables.
// It is safe to call more than once.
func RegisterMigrations() { registerOnce.Do(registerMigrations) }

var registerOnce sync.Once

func registerMigrations() {
	migrate.Register("0000_00_00_000040_create_panel_activities_table",
		func(s *migrate.Schema) error {
			return s.Create("panel_activities", func(t *migrate.Table) {
				t.ID()
				t.ForeignID("user_id").Index()
				t.String("action", 20)
				t.String("resource", 60)
				t.BigInteger("record_id")
				t.DateTime("created_at")
			})
		},
		func(s *migrate.Schema) error { return s.Drop("panel_activities") })
	migrate.Register("0000_00_00_000041_create_panel_settings_table",
		func(s *migrate.Schema) error {
			return s.Create("panel_settings", func(t *migrate.Table) {
				t.ID()
				t.String("name", 100).Unique()
				t.Text("value")
				t.DateTime("updated_at")
			})
		},
		func(s *migrate.Schema) error { return s.Drop("panel_settings") })
}

func (p *Panel) record(c *web.Context, action, slug string, id int64) {
	if !p.cfg.Activity || p.App.DB == nil {
		return
	}
	a := Activity{UserID: auth.ID(c), Action: action, Resource: slug, RecordID: id, CreatedAt: time.Now().UTC()}
	_ = database.For[Activity](p.App.DB).Create(c.Context(), &a)
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func strconvF(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

// AllowIDs is a panel.access rule for a fixed list of user ids, such as
// PANEL_ADMIN_IDS=1,7 from .env. An empty list lets nobody in.
func AllowIDs(list string) auth.Rule {
	ids := map[int64]bool{}
	for _, s := range strings.Split(list, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			ids[n] = true
		}
	}
	return func(_ *web.Context, uid int64, _ any) bool { return ids[uid] }
}

// overlay reads a file from top and, when top has none, from base.
type overlay struct{ top, base fs.FS }

func (o overlay) Open(name string) (fs.File, error) {
	f, err := o.top.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return o.base.Open(name)
	}
	return f, err
}
