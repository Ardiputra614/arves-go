package panel_test

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/arvestest"
	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/panel"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/validate"
	"github.com/Ardiputra614/arves-go/web"
)

type Topic struct {
	database.Model
	database.SoftDeletes
	Name  string `db:"name"`
	Slug  string `db:"slug"`
	Site  string `db:"site"`
	Photo string `db:"photo"`
	Shop  int64  `db:"shop"`
	Rank  int64  `db:"rank_no"`
}

func (Topic) TableName() string { return "topics" }

func init() {
	auth.RegisterMigrations()
	auth.RegisterTwoFactorMigrations()
	migrate.Register("2026_01_01_000003_create_topics", func(s *migrate.Schema) error {
		return s.Create("topics", func(t *migrate.Table) {
			t.ID()
			t.String("name")
			t.String("slug").Unique()
			t.String("site").Default("")
			t.String("photo").Default("")
			t.BigInteger("shop").Default(1)
			t.BigInteger("rank_no").Default(0)
			t.Timestamps()
			t.SoftDeletes()
		})
	}, func(s *migrate.Schema) error { return s.Drop("topics") })
}

type account struct{ hash string }

func topicPanel(t *testing.T) (*arvestest.Client, *arvestest.Client, *database.DB, *int) {
	t.Helper()
	t.Chdir(t.TempDir())
	sqldb, _ := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { sqldb.Close() })
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("main", sqldb, d)
	if _, err := migrate.Up(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	cfg := config.App{Name: "Toko", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "id", Timezone: "UTC", Port: 8080, Debug: true}
	app, err := foundation.New(cfg, foundation.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	app.DB = db
	auth.Define("panel.access", func(_ *web.Context, uid int64, _ any) bool { return uid == 1 })
	hash, _ := auth.Hash("kata-sandi-lama")
	me := &account{hash: hash}
	changes := 0
	p := panel.New(app, panel.Config{
		LogoutPath: "/keluar",
		Changed:    func(context.Context) error { changes++; return nil },
		Account: &panel.Account{
			Find: func(context.Context, int64) (string, string, error) { return "a@toko.test", me.hash, nil },
			SavePassword: func(_ context.Context, _ int64, pass string) error {
				h, err := auth.Hash(pass)
				me.hash = h
				return err
			},
			QR: func(s string) ([]byte, error) { return []byte(s), nil },
		},
		Notices: func(*web.Context) ([]panel.Notice, error) {
			return []panel.Notice{{Title: "Belum diisi", Text: "Alamat"}}, nil
		},
	})
	panel.Add(p, panel.Resource[Topic]{
		Slug: "topik", Label: "Topik", OrderBy: []string{"rank_no", "name"},
		Scope: func(q *database.Query[Topic]) *database.Query[Topic] { return q.Where("shop", 1) },
		Table: []*panel.Column{panel.Text("name"), panel.Badge("shop").Format(func(s string) string { return "Toko " + s })},
		Form: []*panel.Field{
			panel.TextInput("name").Required().Section("Utama"),
			panel.SlugInput("slug", "name").Required().Unique(),
			panel.URLInput("site"),
			panel.NumberInput("rank_no").Default("7"),
			panel.ImageInput("photo").DeleteOld(),
		},
		Check: func(_ context.Context, it *Topic) (validate.Errors, error) {
			if it.Rank > 100 {
				return validate.Errors{"rank_no": {"terlalu jauh"}}, nil
			}
			it.Shop = 1
			return nil, nil
		},
		CanDelete: func(_ context.Context, it Topic) error {
			if it.Name == "Penting" {
				return panel.Refuse("Penting masih dipakai")
			}
			return nil
		},
		ViewURL: func(it Topic) string { return "/t/" + it.Slug },
	})
	app.Router.Group("", func(r *router.Router) {
		r.Use(auth.Track(db))
		r.Get("/login", func(c *web.Context) error { auth.Login(c, 1); return c.Text(200, "in") })
		p.MountOn(r)
	})
	c, other := arvestest.New(t, app.Handler()), arvestest.New(t, app.Handler())
	c.Get("/login")
	other.Get("/login")
	return c, other, db, &changes
}

func TestPanelRecordRules(t *testing.T) {
	c, _, db, changes := topicPanel(t)
	ctx := context.Background()
	c.Get("/admin").AssertOK().AssertSee("Belum diisi", "Amankan akun ini", `action="/keluar"`)
	c.Get("/admin/topik/create").AssertOK().AssertSee("Utama</h2>", `name="rank_no" value="7"`, `type="url"`)
	add := func(f arvestest.Form) *arvestest.Response { return c.Post("/admin/topik", f) }
	add(arvestest.Form{"name": "Kopi & Teh", "rank_no": "2"}).AssertRedirect("/admin/topik")
	add(arvestest.Form{"name": "Kopi Teh", "rank_no": "2"}).AssertStatus(422).AssertSee("sudah dipakai topik lain", `value="kopi-teh"`)
	add(arvestest.Form{"name": "X", "slug": "A b", "site": "javascript:alert(1)", "rank_no": "2"}).AssertStatus(422).AssertSee("pakai huruf kecil", "diawali https://")
	add(arvestest.Form{"name": "X", "rank_no": "200"}).AssertStatus(422).AssertSee("terlalu jauh")
	add(arvestest.Form{"name": "Penting", "rank_no": "1", "site": "https://x.test"}).AssertRedirect("/admin/topik")
	if *changes != 2 {
		t.Error("Changed ran", *changes, "times")
	}
	list := c.Get("/admin/topik").AssertOK().AssertSee("Toko 1", `href="/t/kopi-teh"`).Body
	if strings.Index(list, "Penting") > strings.Index(list, "Kopi &amp; Teh") {
		t.Error("the list ignores OrderBy")
	}
	kopi, _ := database.For[Topic](db).Where("slug", "kopi-teh").First(ctx)
	penting, _ := database.For[Topic](db).Where("slug", "penting").First(ctx)
	// saving a record keeps its own slug
	c.Post("/admin/topik/"+itoa(kopi.ID), arvestest.Form{"name": "Kopi", "slug": "kopi-teh", "rank_no": "3"}).AssertRedirect("/admin/topik")

	c.Post("/admin/topik/"+itoa(penting.ID)+"/delete", nil).AssertRedirect("/admin/topik")
	c.Get("/admin/topik").AssertSee("Penting masih dipakai", "/t/penting")
	c.Post("/admin/topik/bulk-delete", arvestest.Form{"ids": itoa(penting.ID)}).AssertRedirect("/admin/topik")
	c.Post("/admin/topik/"+itoa(penting.ID)+"/force-delete", nil)
	if n, _ := database.For[Topic](db).Count(ctx); n != 2 {
		t.Error("CanDelete was skipped, rows left:", n)
	}
}

// Every action stays inside Scope, bulk delete, restore and force delete too.
func TestPanelActionsStayInScope(t *testing.T) {
	c, _, db, _ := topicPanel(t)
	ctx := context.Background()
	other := Topic{Name: "Toko lain", Slug: "lain", Shop: 2}
	gone := Topic{Name: "Terhapus", Slug: "terhapus", Shop: 2}
	for _, it := range []*Topic{&other, &gone} {
		if err := database.For[Topic](db).Create(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.For[Topic](db).Destroy(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	c.Get("/admin/topik").AssertDontSee("Toko lain")
	c.Post("/admin/topik/bulk-delete", arvestest.Form{"ids": itoa(other.ID)})
	c.Post("/admin/topik/"+itoa(other.ID)+"/delete", nil).AssertStatus(404)
	c.Post("/admin/topik/"+itoa(other.ID)+"/force-delete", nil).AssertStatus(404)
	c.Post("/admin/topik/"+itoa(gone.ID)+"/restore", nil).AssertStatus(404)
	c.Post("/admin/topik/"+itoa(gone.ID)+"/force-delete", nil).AssertStatus(404)
	live, _ := database.For[Topic](db).Count(ctx)
	all, _ := database.For[Topic](db).WithTrashed().Count(ctx)
	if live != 1 || all != 2 {
		t.Fatalf("another shop's records changed: %d live, %d in all", live, all)
	}
}

func TestPanelDeletesReplacedFiles(t *testing.T) {
	c, _, db, _ := topicPanel(t)
	form := map[string]string{"name": "Foto", "slug": "foto", "rank_no": "1"}
	upload(t, c, "/admin/topik", form, map[string]string{"photo": png}).AssertRedirect("/admin/topik")
	it, _ := database.For[Topic](db).First(context.Background())
	upload(t, c, "/admin/topik/"+itoa(it.ID), form, map[string]string{"photo": png}).AssertRedirect("/admin/topik")
	if n := stored(t); len(n) != 1 || strings.HasSuffix(n[0], it.Photo) {
		t.Fatal("after replacing:", n)
	}
	c.Post("/admin/topik/"+itoa(it.ID)+"/delete", nil)
	if n := stored(t); len(n) != 1 {
		t.Fatal("a soft delete must keep the file:", n)
	}
	c.Post("/admin/topik/"+itoa(it.ID)+"/force-delete", nil)
	if n := stored(t); len(n) != 0 {
		t.Fatal("after deleting for good:", n)
	}
}

func TestPanelAccount(t *testing.T) {
	c, other, db, _ := topicPanel(t)
	other.Get("/admin").AssertOK()
	c.Get("/admin/account").AssertOK().AssertSee("a@toko.test", "data:image/png;base64,")
	c.Post("/admin/account/password", arvestest.Form{"current": "salah", "password": "pendek", "again": "x"}).
		AssertStatus(422).AssertSee("Password sekarang salah.", "Minimal 10 karakter.", "Tidak sama")
	c.Post("/admin/account/password", arvestest.Form{"current": "kata-sandi-lama", "password": "kata-sandi-baru", "again": "kata-sandi-baru"}).AssertRedirect("/admin/account")
	page := c.Get("/admin/account").AssertOK().AssertSee("Password diganti").Body
	other.Get("/admin") // Track ends the session that the new password logged out
	other.Get("/admin").AssertRedirect("/login")

	secret := regexp.MustCompile(`class="secret">([A-Z2-7]+)<`).FindStringSubmatch(page)
	if secret == nil {
		t.Fatal("no secret on the page")
	}
	code := func(ahead time.Duration) string { s, _ := auth.TOTPCode(secret[1], time.Now().Add(ahead)); return s }
	c.Post("/admin/account/two-factor/on", arvestest.Form{"pass": "salah", "code": code(0)}).AssertStatus(422)
	c.Post("/admin/account/two-factor/on", arvestest.Form{"pass": "kata-sandi-baru", "code": "000"}).AssertStatus(422).AssertSee("Kode tidak cocok")
	r := c.Post("/admin/account/two-factor/on", arvestest.Form{"pass": "kata-sandi-baru", "code": code(0)}).AssertOK().AssertSee("Simpan kode cadangan", "Menyala")
	if n := strings.Count(r.Body, "<li>"); n < 8 {
		t.Fatal("recovery codes shown:", n)
	}
	if on, _ := auth.TwoFactorOn(context.Background(), db, 1); !on {
		t.Fatal("two-factor is not on")
	}
	c.Get("/admin").AssertOK().AssertDontSee("Amankan akun ini")
	c.Get("/admin/account").AssertDontSee(secret[1])
	c.Post("/admin/account/two-factor/off", arvestest.Form{"pass": "kata-sandi-baru", "code": "salah"}).AssertStatus(422)
	c.Post("/admin/account/two-factor/off", arvestest.Form{"pass": "kata-sandi-baru", "code": code(30 * time.Second)}).AssertRedirect("/admin/account")
}

// A browser left logged in is no place to guess the password without end.
func TestPanelAccountStopsPasswordGuessing(t *testing.T) {
	c, other, _, _ := topicPanel(t)
	c.Get("/admin/account").AssertOK()
	for range 5 {
		c.Post("/admin/account/two-factor/on", arvestest.Form{"pass": "salah", "code": "000"}).AssertStatus(422).AssertSee("Password salah.")
	}
	right := arvestest.Form{"current": "kata-sandi-lama", "password": "kata-sandi-baru", "again": "kata-sandi-baru"}
	c.Post("/admin/account/password", right).AssertStatus(422).AssertSee("Terlalu banyak percobaan. Coba lagi 15 menit lagi.")
	other.Get("/admin/account").AssertOK()
	other.Post("/admin/account/password", right).AssertStatus(422) // the same user in another browser
}
