package panel_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/arvestest"
	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/panel"
	"github.com/Ardiputra614/arves-go/web"
)

type Memo struct {
	database.Model
	database.SoftDeletes
	Name string `db:"name"`
	Shop int64  `db:"shop"`
}

func init() {
	migrate.Register("2026_01_01_000011_create_memos", func(s *migrate.Schema) error {
		return s.Create("memos", func(t *migrate.Table) {
			t.ID()
			t.String("name")
			t.BigInteger("shop")
			t.Timestamps()
			t.SoftDeletes()
		})
	}, func(s *migrate.Schema) error { return s.Drop("memos") })
}

type memoPanel struct {
	*arvestest.Client
	db  *database.DB
	log *bytes.Buffer
}

func newMemoPanel(t *testing.T, cfg panel.Config, r panel.Resource[Memo]) memoPanel {
	t.Helper()
	sqldb, _ := sql.Open("sqlite", "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared")
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { sqldb.Close() })
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("main", sqldb, d)
	if _, err := migrate.Up(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	app, err := foundation.New(config.App{Name: "Toko", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "id", Timezone: "UTC", Port: 8080},
		foundation.Options{Logger: slog.New(slog.NewTextHandler(log, nil))})
	if err != nil {
		t.Fatal(err)
	}
	app.DB = db
	auth.Define("panel.access", func(_ *web.Context, uid int64, _ any) bool { return uid == 1 })
	app.Router.Get("/login", func(c *web.Context) error { auth.Login(c, 1); return c.Text(200, "in") })
	p := panel.New(app, cfg)
	r.Table = []*panel.Column{panel.Text("name")}
	r.Form = []*panel.Field{panel.TextInput("name").Required()}
	panel.Add(p, r)
	p.Mount()
	c := arvestest.New(t, app.Handler())
	c.Get("/login")
	return memoPanel{c, db, log}
}

func (p memoPanel) add(t *testing.T, name string, shop int64, trashed bool) int64 {
	t.Helper()
	ctx := context.Background()
	m := Memo{Name: name, Shop: shop}
	if err := database.For[Memo](p.db).Create(ctx, &m); err != nil {
		t.Fatal(err)
	}
	if trashed {
		if _, err := database.For[Memo](p.db).Destroy(ctx, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	return m.ID
}

// state is "live", "trashed" or "gone".
func (p memoPanel) state(id int64) string {
	m, err := database.For[Memo](p.db).WithTrashed().Find(context.Background(), id)
	switch {
	case database.IsNotFound(err):
		return "gone"
	case m.Trashed():
		return "trashed"
	}
	return "live"
}

// Every action stays inside Scope: guessing the id of a record of another
// shop must not reach it.
func TestPanelActionsStayInsideScope(t *testing.T) {
	for name, scope := range map[string]func(q *database.Query[Memo]) *database.Query[Memo]{
		"one shop":  func(q *database.Query[Memo]) *database.Query[Memo] { return q.Where("shop", 1) },
		"two shops": func(q *database.Query[Memo]) *database.Query[Memo] { return q.Where("shop", 1).OrWhere("shop", 3) },
	} {
		t.Run(name, func(t *testing.T) {
			p := newMemoPanel(t, panel.Config{}, panel.Resource[Memo]{Scope: scope})
			live, trashed := p.add(t, "asing", 2, false), p.add(t, "asing terhapus", 2, true)
			stay := p.add(t, "tetap", 1, false)
			url := func(id int64, action string) string { return fmt.Sprintf("/admin/memos/%d%s", id, action) }

			p.Get(url(live, "/edit")).AssertStatus(http.StatusNotFound)
			p.Post(url(live, ""), arvestest.Form{"name": "diubah"}).AssertStatus(http.StatusNotFound)
			p.Post(url(live, "/delete"), nil).AssertStatus(http.StatusNotFound)
			p.Post(url(live, "/force-delete"), nil).AssertStatus(http.StatusNotFound)
			p.Post(url(trashed, "/force-delete"), nil).AssertStatus(http.StatusNotFound)
			p.Post(url(trashed, "/restore"), nil).AssertStatus(http.StatusNotFound)
			p.Post("/admin/memos/bulk-delete", arvestest.Form{"ids": fmt.Sprint(live)}).AssertRedirect("/admin/memos")
			if p.state(live) != "live" || p.state(trashed) != "trashed" || p.state(stay) != "live" {
				t.Fatalf("outside Scope: %s, %s; inside: %s", p.state(live), p.state(trashed), p.state(stay))
			}

			// Inside Scope the same actions work, on that record alone.
			own := p.add(t, "milik sendiri", 1, false)
			p.Post(url(own, "/delete"), nil).AssertRedirect("/admin/memos")
			if p.state(own) != "trashed" {
				t.Error("delete:", p.state(own))
			}
			p.Post(url(own, "/restore"), nil).AssertRedirect("/admin/memos")
			if p.state(own) != "live" {
				t.Error("restore:", p.state(own))
			}
			p.Post("/admin/memos/bulk-delete", arvestest.Form{"ids": fmt.Sprint(own)}).AssertRedirect("/admin/memos")
			if p.state(own) != "trashed" {
				t.Error("bulk delete:", p.state(own))
			}
			p.Post(url(own, "/force-delete"), nil).AssertRedirect("/admin/memos?trashed=only")
			if p.state(own) != "gone" || p.state(stay) != "live" || p.state(live) != "live" {
				t.Errorf("force delete: %s; others %s, %s", p.state(own), p.state(stay), p.state(live))
			}
		})
	}
}

var memoActions = []string{"memos.view", "memos.create", "memos.update", "memos.delete"}

// An action without a rule is open to every panel user. That is easy to miss
// (a typo such as "memo.delete" is enough), so the log says it once.
func TestPanelWarnsAboutMissingRules(t *testing.T) {
	auth.Define("memo.delete", func(*web.Context, int64, any) bool { return false }) // a typo
	p := newMemoPanel(t, panel.Config{}, panel.Resource[Memo]{})
	p.Get("/admin").AssertOK()
	p.Get("/admin/memos").AssertOK()
	log := p.log.String()
	if n := strings.Count(log, "no rule"); n != 1 {
		t.Fatalf("%d warnings, want 1:\n%s", n, log)
	}
	for _, a := range memoActions {
		if !strings.Contains(log, a) {
			t.Errorf("%s is not in the warning:\n%s", a, log)
		}
	}
}

func TestStrictPanelRefusesActionsWithoutRule(t *testing.T) {
	p := newMemoPanel(t, panel.Config{Strict: true}, panel.Resource[Memo]{Slug: "catatan"})
	id := p.add(t, "a", 1, false)
	del := fmt.Sprintf("/admin/catatan/%d/delete", id)
	if strings.Contains(p.Get("/admin").AssertOK().Body, "/admin/catatan") {
		t.Error("the menu shows a page the user may not open")
	}
	p.Get("/admin/catatan").AssertStatus(http.StatusForbidden)
	p.Get("/admin/catatan/create").AssertStatus(http.StatusForbidden)
	p.Post(del, nil).AssertStatus(http.StatusForbidden)
	if strings.Contains(p.log.String(), "no rule") {
		t.Error("nothing is open, so nothing to warn about")
	}
	auth.Define("catatan.view", func(*web.Context, int64, any) bool { return true })
	p.Get("/admin/catatan").AssertOK()
	p.Post(del, nil).AssertStatus(http.StatusForbidden)
	if p.state(id) != "live" {
		t.Error("deleted without a rule")
	}
}
