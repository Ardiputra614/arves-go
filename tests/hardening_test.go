package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/tenant"
	"github.com/Ardiputra614/arves-go/web"
)

// browser keeps cookies like a browser does, and can be copied to replay
// a stolen cookie.
type browser struct {
	h       http.Handler
	mu      sync.Mutex
	cookies map[string]*http.Cookie
}

func newBrowser(h http.Handler) *browser { return &browser{h: h, cookies: map[string]*http.Cookie{}} }

func (b *browser) copy() *browser {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := newBrowser(b.h)
	for k, v := range b.cookies {
		c.cookies[k] = v
	}
	return c
}

func (b *browser) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("User-Agent", "test")
	b.mu.Lock()
	for _, c := range b.cookies {
		req.AddCookie(c)
	}
	b.mu.Unlock()
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, req)
	b.mu.Lock()
	for _, c := range w.Result().Cookies() {
		b.cookies[c.Name] = c
	}
	b.mu.Unlock()
	return w
}

func addScopeColumns(t *testing.T, db *database.DB) {
	t.Helper()
	if err := auth.AddTokenScopes(&migrate.Schema{DB: db, Ctx: context.Background()}); err != nil {
		t.Fatal(err)
	}
}

func TestTokenScopes(t *testing.T) {
	db := openDB(t, "")
	addScopeColumns(t, db)
	ctx := context.Background()
	a := newApp(t)
	ok := func(c *web.Context) error { return c.Text(200, "ok "+strconv.FormatInt(auth.ID(c), 10)) }
	api := router.New(a.Kernel)
	api.Use(tenant.Middleware(tenant.FromHeader("X-Tenant"), nil), auth.Bearer(db), auth.Required(""))
	api.Group("/products", func(g *router.Router) {
		g.Use(auth.RequireScopes("products:read"))
		g.Get("/", ok)
	})
	api.Group("/orders", func(g *router.Router) {
		g.Use(auth.ResourceScopes("orders"))
		g.Get("/", ok)
		g.Post("/", ok)
	})
	api.Group("/users", func(g *router.Router) {
		g.Use(auth.RequireScopes("users:manage"))
		g.Get("/", ok)
	})
	h := api
	call := func(method, path, token, tenantID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Tenant", tenantID)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	reader, err := auth.IssueTokenWith(ctx, db, 5, auth.TokenOptions{Name: "kasir", Scopes: []string{"products:read", "orders:read"}, TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	legacy, _ := auth.IssueToken(ctx, db, 5, "old", time.Hour)
	wild, _ := auth.IssueTokenWith(ctx, db, 5, auth.TokenOptions{Name: "orders", Scopes: []string{"orders:*"}})
	bound, _ := auth.IssueTokenWith(ctx, db, 5, auth.TokenOptions{Name: "acme", Scopes: []string{"products:read"}, Tenant: "acme"})
	expired, _ := auth.IssueTokenWith(ctx, db, 5, auth.TokenOptions{Name: "exp", Scopes: []string{"*"}, TTL: time.Nanosecond})

	cases := []struct {
		name, method, path, token, tenant string
		want                              int
	}{
		{"scope granted", "GET", "/products/", reader, "acme", 200},
		{"read scope cannot write", "POST", "/orders/", reader, "acme", 403},
		{"read scope reads", "GET", "/orders/", reader, "acme", 200},
		{"scope not granted", "GET", "/users/", reader, "acme", 403},
		{"token without scopes gets nothing", "GET", "/products/", legacy, "acme", 403},
		{"resource wildcard writes", "POST", "/orders/", wild, "acme", 200},
		{"resource wildcard stays in its resource", "GET", "/products/", wild, "acme", 403},
		{"tenant token in its tenant", "GET", "/products/", bound, "acme", 200},
		{"tenant token in another tenant", "GET", "/products/", bound, "beta", 403},
		{"tenant token without a tenant", "GET", "/products/", bound, "", 404},
		{"expired token", "GET", "/products/", expired, "acme", 401},
		{"unknown token", "GET", "/products/", "arv_nope", "acme", 401},
	}
	for _, c := range cases {
		w := call(c.method, c.path, c.token, c.tenant)
		if w.Code != c.want {
			t.Errorf("%s: %d %s, want %d", c.name, w.Code, w.Body.String(), c.want)
		}
		if strings.Contains(w.Body.String(), c.token) || strings.Contains(w.Header().Get("WWW-Authenticate"), c.token) {
			t.Errorf("%s: the token was echoed back", c.name)
		}
	}
	if w := call("GET", "/users/", reader, "acme"); !strings.Contains(w.Header().Get("WWW-Authenticate"), `insufficient_scope`) {
		t.Errorf("403 must say insufficient_scope: %q", w.Header().Get("WWW-Authenticate"))
	}

	if _, err := auth.IssueTokenWith(ctx, db, 5, auth.TokenOptions{Scopes: []string{"products read"}}); err != auth.ErrBadScope {
		t.Errorf("bad scope accepted: %v", err)
	}

	list, err := auth.Tokens(ctx, db, 5)
	if err != nil || len(list) != 5 {
		t.Fatalf("tokens: %d %v", len(list), err)
	}
	b, _ := json.Marshal(list)
	if strings.Contains(string(b), list[0].Hash) || strings.Contains(string(b), "token_hash") {
		t.Fatal("token hashes must not be in JSON")
	}
	var readerID int64
	for _, tk := range list {
		if tk.Name == "kasir" {
			readerID = tk.ID
		}
	}
	if gone, err := auth.RevokeTokenID(ctx, db, 6, readerID); err != nil || gone {
		t.Fatalf("another user revoked the token: %v %v", gone, err)
	}
	if gone, _ := auth.RevokeTokenID(ctx, db, 5, readerID); !gone {
		t.Fatal("revoke by id failed")
	}
	if w := call("GET", "/products/", reader, "acme"); w.Code != 401 {
		t.Fatalf("revoked token still works: %d", w.Code)
	}

	// tenant.Middleware after Bearer (the membership check needs the user):
	// RequireScopes still refuses a token of another tenant or no tenant.
	late := router.New(a.Kernel)
	late.Use(auth.Bearer(db), auth.Required(""))
	late.Group("/t", func(g *router.Router) {
		g.Use(tenant.Middleware(tenant.FromHeader("X-Tenant"), nil), auth.RequireScopes("products:read"))
		g.Get("/", ok)
	})
	late.Group("/none", func(g *router.Router) {
		g.Use(auth.RequireScopes("products:read"))
		g.Get("/", ok)
	})
	for _, c := range []struct {
		path, tenant string
		want         int
	}{{"/t/", "acme", 200}, {"/t/", "beta", 403}, {"/none/", "", 403}} {
		req := httptest.NewRequest("GET", c.path, nil)
		req.Header.Set("Authorization", "Bearer "+bound)
		req.Header.Set("X-Tenant", c.tenant)
		w := httptest.NewRecorder()
		late.ServeHTTP(w, req)
		if w.Code != c.want {
			t.Errorf("tenant checked after Bearer, %s %q: %d want %d", c.path, c.tenant, w.Code, c.want)
		}
	}

	// RateKey counts per token, not per IP.
	var key string
	rk := auth.Bearer(db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { key = auth.RateKey(r) }))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+wild)
	rk.ServeHTTP(httptest.NewRecorder(), req)
	if !strings.HasPrefix(key, "token:") {
		t.Fatalf("rate key %q", key)
	}
}

// The old api_tokens table (no scopes column) keeps working for IssueToken
// and Bearer; this test's DB uses that schema.
func TestLegacyTokenTableStillWorks(t *testing.T) {
	db := openDB(t, "")
	ctx := context.Background()
	plain, err := auth.IssueToken(ctx, db, 3, "cli", 0)
	if err != nil {
		t.Fatalf("IssueToken on the old table: %v", err)
	}
	h := auth.Bearer(db)(auth.Required("")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+plain)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("legacy token: %d", w.Code)
	}
}

func sessionApp(t *testing.T, opt auth.TrackOptions) (http.Handler, *database.DB) {
	db := openDB(t, "")
	a := newApp(t)
	a.Router.Group("", func(g *router.Router) {
		g.Use(auth.TrackWith(db, opt))
		g.Get("/in", func(c *web.Context) error { auth.Login(c, 9); return c.Text(200, "ok") })
		g.Get("/out", func(c *web.Context) error { auth.Logout(c); return c.Text(200, "bye") })
		g.Get("/rotate", func(c *web.Context) error { auth.RotateSession(c); return c.Text(200, "rotated") })
		g.Get("/me", func(c *web.Context) error {
			if !auth.LoggedIn(c) {
				return c.Text(401, "out")
			}
			return c.Text(200, "in")
		})
		g.Get("/devices", func(c *web.Context) error {
			list, err := auth.Devices(c, db)
			if err != nil {
				return err
			}
			return c.JSON(200, list)
		})
		g.Get("/kick/{id}", func(c *web.Context) error {
			id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
			return auth.LogoutDevice(c, db, id)
		})
	})
	return a.Handler(), db
}

// me follows the redirect Track sends to a revoked session, like a browser.
func me(b *browser) string {
	w := b.get("/me")
	if w.Code == 303 {
		w = b.get("/me")
	}
	return w.Body.String()
}

func TestLogoutRevokesCopiedCookie(t *testing.T) {
	h, db := sessionApp(t, auth.TrackOptions{})
	laptop := newBrowser(h)
	laptop.get("/in")
	if me(laptop) != "in" {
		t.Fatal("not logged in")
	}
	if n, _ := database.For[auth.Device](db).Count(context.Background()); n != 1 {
		t.Fatalf("Login under Track must record the device at once: %d", n)
	}
	stolen := laptop.copy()
	laptop.get("/out")
	if me(laptop) != "out" {
		t.Fatal("logout failed")
	}
	if got := me(stolen); got != "out" {
		t.Fatalf("a cookie copied before logout still works: %q", got)
	}
}

func TestRotateSessionRevokesOldCookie(t *testing.T) {
	h, _ := sessionApp(t, auth.TrackOptions{})
	b := newBrowser(h)
	b.get("/in")
	before := b.copy()
	b.get("/rotate")
	if me(b) != "in" {
		t.Fatal("rotation logged the user out")
	}
	if got := me(before); got != "out" {
		t.Fatalf("cookie from before the privilege change still works: %q", got)
	}
}

func TestLogoutOneAndAllDevices(t *testing.T) {
	h, db := sessionApp(t, auth.TrackOptions{})
	laptop, phone := newBrowser(h), newBrowser(h)
	laptop.get("/in")
	phone.get("/in")
	var list []map[string]any
	json.Unmarshal(laptop.get("/devices").Body.Bytes(), &list)
	if len(list) != 2 {
		t.Fatalf("devices: %v", list)
	}
	var phoneID int64
	for _, d := range list {
		if d["current"] == false {
			phoneID = int64(d["id"].(float64))
		}
		if _, leak := d["session_key"]; leak {
			t.Fatal("the device key must not be in JSON")
		}
	}
	laptop.get("/kick/" + strconv.FormatInt(phoneID, 10))
	if me(phone) != "out" || me(laptop) != "in" {
		t.Fatal("logging out one device")
	}
	phone.get("/in")
	if err := auth.LogoutEverywhere(context.Background(), db, 9); err != nil {
		t.Fatal(err)
	}
	if me(phone) != "out" || me(laptop) != "out" {
		t.Fatal("logout everywhere")
	}
}

func TestMaxSessionsAndIdleTimeout(t *testing.T) {
	h, db := sessionApp(t, auth.TrackOptions{MaxSessions: 2, IdleTimeout: time.Hour})
	first, second, third := newBrowser(h), newBrowser(h), newBrowser(h)
	first.get("/in")
	time.Sleep(10 * time.Millisecond)
	second.get("/in")
	time.Sleep(10 * time.Millisecond)
	third.get("/in")
	if me(first) != "out" {
		t.Fatal("the oldest device must be logged out past MaxSessions")
	}
	if me(second) != "in" || me(third) != "in" {
		t.Fatal("the newest devices stay logged in")
	}
	// A device not seen for longer than IdleTimeout is refused on the server.
	old := time.Now().UTC().Add(-2 * time.Hour)
	if _, err := database.For[auth.Device](db).WithoutTenant().Update(context.Background(), map[string]any{"last_seen_at": old}); err != nil {
		t.Fatal(err)
	}
	if me(second) != "out" {
		t.Fatal("an idle device must be logged out")
	}
	if n, _ := auth.PruneDevices(context.Background(), db, time.Hour); n != 1 {
		t.Fatalf("prune removed %d, want the 1 idle device left", n)
	}
}

func TestConcurrentRequestsOnOneSession(t *testing.T) {
	h, db := sessionApp(t, auth.TrackOptions{})
	b := newBrowser(h)
	b.get("/in")
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := b.copy().get("/me").Body.String(); got != "in" {
				t.Errorf("concurrent request: %q", got)
			}
		}()
	}
	wg.Wait()
	if n, _ := database.For[auth.Device](db).Count(context.Background()); n != 1 {
		t.Fatalf("concurrent requests made %d devices", n)
	}
}
