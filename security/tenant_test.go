package security_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/tenant"
	"github.com/Ardiputra614/arves-go/web"
)

func tokenDB(t *testing.T) *database.DB {
	t.Helper()
	sqldb, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { sqldb.Close() })
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("main", sqldb, d)
	s := &migrate.Schema{DB: db, Ctx: context.Background()}
	if err := s.Create("api_tokens", func(t *migrate.Table) {
		t.ID()
		t.BigInteger("user_id")
		t.String("name")
		t.String("token_hash", 64).Unique()
		t.Text("scopes").Nullable()
		t.String("tenant", 64).Nullable()
		t.DateTime("last_used_at").Nullable()
		t.DateTime("expires_at").Nullable()
		t.Timestamps()
	}); err != nil {
		t.Fatal(err)
	}
	return db
}

func bearer(h http.Handler, path, token, tenantID string) int {
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Tenant", tenantID)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code
}

// A token bound to a tenant must never work outside it, whatever the order of
// the middleware, also on routes with no tenant.Middleware and no scopes.
func TestTenantTokenNeedsItsTenant(t *testing.T) {
	db := tokenDB(t)
	bound, err := auth.IssueTokenWith(context.Background(), db, 5, auth.TokenOptions{Name: "acme", Tenant: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	free, _ := auth.IssueToken(context.Background(), db, 5, "free", 0)
	ran := 0
	ok := func(c *web.Context) error { ran++; return c.Text(200, "ok") }
	raw := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { ran++ })
	of := tenant.Public(tenant.FromHeader("X-Tenant"))

	a := app(t)
	r := router.New(a.Kernel)
	r.Group("/before", func(g *router.Router) {
		g.Use(of, auth.Bearer(db), auth.Required(""))
		g.Get("/", ok)
	})
	r.Group("/after", func(g *router.Router) {
		g.Use(auth.Bearer(db), auth.Required(""), of)
		g.Get("/", ok)
		g.Mount("/raw", raw)
	})
	r.Group("/none", func(g *router.Router) {
		g.Use(auth.Bearer(db), auth.Required(""))
		g.Get("/", ok)
		g.Mount("/raw", raw)
	})

	for _, c := range []struct {
		path, token, tenant string
		want                int
	}{
		{"/before/", bound, "acme", 200},
		{"/before/", bound, "beta", 403},
		{"/before/", bound, "", 404}, // no tenant: tenant.Public answers first
		{"/after/", bound, "acme", 200},
		{"/after/", bound, "beta", 403},
		{"/after/", bound, "", 404},
		{"/after/raw/", bound, "acme", 200},
		{"/after/raw/", bound, "beta", 403},
		{"/none/", bound, "", 403},
		{"/none/", bound, "acme", 403}, // the header alone is not a tenant
		{"/none/raw/", bound, "acme", 403},
		{"/none/", free, "", 200},
		{"/after/", free, "beta", 200}, // a token without tenant is not limited
	} {
		before := ran
		if got := bearer(r, c.path, c.token, c.tenant); got != c.want {
			t.Errorf("%s tenant %q: %d, want %d", c.path, c.tenant, got, c.want)
		}
		if c.want != 200 && ran != before {
			t.Errorf("%s tenant %q: the handler ran anyway", c.path, c.tenant)
		}
	}
}

func TestTenantMiddlewareWithoutCheckRefuses(t *testing.T) {
	a := app(t)
	ok := func(c *web.Context) error { return c.Text(200, "ok") }
	r := router.New(a.Kernel)
	r.Group("/nil", func(g *router.Router) {
		g.Use(tenant.Middleware(tenant.FromHeader("X-Tenant"), nil))
		g.Get("/", ok)
	})
	r.Group("/public", func(g *router.Router) {
		g.Use(tenant.Public(tenant.FromHeader("X-Tenant")))
		g.Get("/", ok)
	})
	if got := bearer(r, "/nil/", "x", "acme"); got != 403 {
		t.Errorf("nil allow: %d, want 403", got)
	}
	if got := bearer(r, "/public/", "x", "acme"); got != 200 {
		t.Errorf("public: %d, want 200", got)
	}
	ctx := tenant.With(context.Background(), "acme")
	for _, name := range []string{"../beta/x", "a/../../beta/x", "..\\beta\\x"} {
		if got := tenant.Path(ctx, name); got != "tenants/acme/beta/x" {
			t.Errorf("Path(%q) = %q, left the tenant folder", name, got)
		}
	}
}
