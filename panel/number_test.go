package panel_test

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"strconv"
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
	"github.com/Ardiputra614/arves-go/web"
)

type Coupon struct {
	database.Model
	Code  string    `db:"code"`
	Value float64   `db:"value"`
	Least float64   `db:"least"`
	Uses  int       `db:"uses"`
	Born  time.Time `db:"born"`
	From  time.Time `db:"valid_from"`
}

func init() {
	migrate.Register("2026_01_01_000009_create_coupons", func(s *migrate.Schema) error {
		return s.Create("coupons", func(t *migrate.Table) {
			t.ID()
			t.String("code")
			t.Decimal("value", 12, 2)
			t.Decimal("least", 15, 2)
			t.Integer("uses")
			t.DateTime("born").Nullable()
			t.DateTime("valid_from").Nullable()
			t.Timestamps()
		})
	}, func(s *migrate.Schema) error { return s.Drop("coupons") })
}

func couponPanel(t *testing.T) (*arvestest.Client, func() Coupon) {
	t.Helper()
	sqldb, _ := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { sqldb.Close() })
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("main", sqldb, d)
	if _, err := migrate.Up(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	cfg := config.App{Name: "Toko", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "id", Timezone: "Asia/Jakarta", Port: 8080, Debug: true}
	app, err := foundation.New(cfg, foundation.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	app.DB = db
	auth.Define("panel.access", func(_ *web.Context, uid int64, _ any) bool { return uid == 1 })
	auth.Define("reports.view", func(*web.Context, int64, any) bool { return false })
	app.Router.Get("/login", func(c *web.Context) error { auth.Login(c, 1); return c.Text(200, "in") })
	p := panel.New(app, panel.Config{Home: "/admin/ringkasan"})
	p.AddLink(panel.Link{Label: "Pesanan", Href: "/admin/pesanan", Icon: "receipt"})
	panel.Add(p, panel.Resource[Coupon]{
		Label: "Kupon", Table: []*panel.Column{panel.Text("code"), panel.Money("least"), panel.Date("valid_from"), panel.Text("value"),
			panel.Computed("Dipakai", func(_ context.Context, ids []int64) (map[int64]string, error) {
				return map[int64]string{ids[0]: "sudah " + strconv.Itoa(len(ids)) + " kali"}, nil
			})},
		Form: []*panel.Field{
			panel.TextInput("code").Required(),
			panel.NumberInput("value").Min(0).Max(100),
			panel.MoneyInput("least").Max(5000000),
			panel.NumberInput("uses").Max(5000),
			panel.DateInput("born"),
			panel.DateInput("valid_from").Local(),
		},
	})
	p.AddLink(panel.Link{Label: "Laporan", Href: "/admin/laporan", Ability: "reports.view"})
	p.Mount()
	app.Router.Group("/admin", func(g *router.Router) {
		g.Get("/ringkasan", func(c *web.Context) error {
			var on []string
			for _, it := range p.Menu(c) {
				on = append(on, it.Label+map[bool]string{true: "*"}[it.Active])
			}
			return c.Text(200, strings.Join(on, ","))
		})
	})
	c := arvestest.New(t, app.Handler())
	c.Get("/login")
	return c, func() Coupon {
		it, err := database.For[Coupon](db).OrderBy("-id").First(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
}

// Rupiah with dots, decimals and dates mean the same in every column type,
// and saving an unchanged form changes nothing.
func TestPanelNumbersAndDates(t *testing.T) {
	c, last := couponPanel(t)
	form := arvestest.Form{"code": "HEMAT", "value": "2,5", "least": "1.250.000", "uses": "1.000", "born": "2026-12-01", "valid_from": "2026-12-01"}
	c.Post("/admin/coupons", form).AssertStatus(303)
	it := last()
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	if it.Value != 2.5 || it.Least != 1250000 || it.Uses != 1000 ||
		!it.Born.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) || !it.From.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, jakarta)) {
		t.Fatalf("saved %+v", it)
	}
	c.Get("/admin/coupons").AssertOK().AssertSee("1.250.000", "2026-12-01", "2.5", "sudah 1 kali", "Dipakai").AssertDontSee("e+06", "2026-11-30")
	c.Get("/admin/coupons/export.csv").AssertSee("1250000,2026-12-01,2.5,sudah 1 kali", ",Dipakai").AssertDontSee("e+06")
	c.Get("/admin/coupons/1/edit").AssertSee(`value="1250000"`, `value="2.5"`, `value="2026-12-01"`).AssertDontSee("2026-11-30")
	c.Post("/admin/coupons/1", arvestest.Form{"code": "HEMAT", "value": "2.5", "least": "1250000", "uses": "1000", "born": "2026-12-01", "valid_from": "2026-12-01"}).AssertStatus(303)
	if again := last(); again.Value != 2.5 || again.Least != it.Least || !again.Born.Equal(it.Born) || !again.From.Equal(it.From) {
		t.Fatalf("saving again changed %+v", again)
	}

	c.Post("/admin/coupons/1", arvestest.Form{"code": "HEMAT", "least": "1.250,50"}).AssertStatus(303)
	if it := last(); it.Least != 1250.5 {
		t.Fatal(it.Least)
	}
	c.Get("/admin/coupons/1/edit").AssertSee(`value="1250,5"`)
	// The limits look at the number that is saved.
	c.Post("/admin/coupons", arvestest.Form{"code": "X", "uses": "6.000"}).AssertStatus(422).AssertSee("maksimal 5000")
	c.Post("/admin/coupons", arvestest.Form{"code": "X", "uses": "1,5"}).AssertStatus(422).AssertSee("harus bilangan bulat")
	c.Post("/admin/coupons", arvestest.Form{"code": "X", "least": "5.000.001"}).AssertStatus(422).AssertSee("maksimal 5000000")
	c.Post("/admin/coupons", arvestest.Form{"code": "X", "value": "1.2.3"}).AssertStatus(422).AssertSee("harus angka")
}

// Pages of the app itself stand in the menu, also under the panel's prefix.
func TestPanelLinksAndHome(t *testing.T) {
	c, _ := couponPanel(t)
	c.Get("/admin").AssertRedirect("/admin/ringkasan")
	if got := c.Get("/admin/ringkasan").Body; got != "Dasbor*,Pesanan,Kupon" {
		t.Fatal(got)
	}
	c.Get("/admin/coupons").AssertSee(`href="/admin/pesanan"`, `href="/admin/ringkasan"`, "Buka Pesanan", "Tambah kupon").AssertDontSee("Laporan")
}
