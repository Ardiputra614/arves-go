package tests

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/web"
)

// plainApp is an app that never heard of auth.Track.
func plainApp(t *testing.T, db *database.DB, o foundation.Options) *foundation.App {
	t.Helper()
	if o.Logger == nil {
		o.Logger = quiet
	}
	a, err := foundation.New(config.App{Name: "T", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "en", Timezone: "UTC", Port: 8080}, o)
	if err != nil {
		t.Fatal(err)
	}
	a.DB = db
	loginRoutes(a.Router)
	return a
}

func loginRoutes(r *router.Router) {
	r.Get("/in", func(c *web.Context) error { auth.Login(c, 9); return c.Text(200, "ok") })
	r.Get("/out", func(c *web.Context) error { auth.Logout(c); return c.Text(200, "bye") })
	r.Get("/me", func(c *web.Context) error {
		if !auth.LoggedIn(c) {
			return c.Text(401, "out")
		}
		return c.Text(200, "in")
	})
}

func deviceCount(t *testing.T, db *database.DB) int64 {
	t.Helper()
	n, err := database.For[auth.Device](db).Count(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Without any setup, logging out ends the session on the server too.
func TestLogoutRevokesCopiedCookieByDefault(t *testing.T) {
	db := openDB(t, "")
	laptop := newBrowser(plainApp(t, db, foundation.Options{}).Handler())
	laptop.get("/in")
	stolen := laptop.copy()
	if laptop.get("/me").Code != 200 || stolen.get("/me").Code != 200 {
		t.Fatal("not logged in")
	}
	if n := deviceCount(t, db); n != 1 {
		t.Errorf("one login must be one device, not %d", n)
	}
	laptop.get("/out")
	if got := stolen.get("/me"); got.Code != 401 {
		t.Errorf("a cookie copied before logout still works: %d", got.Code)
	}
	if laptop.get("/in"); laptop.get("/me").Code != 200 {
		t.Fatal("logging in again")
	}
	if err := auth.LogoutEverywhere(context.Background(), db, 9); err != nil {
		t.Fatal(err)
	}
	if laptop.get("/me").Code != 401 {
		t.Fatal("LogoutEverywhere without auth.Track in the app")
	}
}

// A visitor without a login costs no query, and auth.Track inside an app
// that tracks by default does not ask the database again.
func TestDefaultTrackingAsksOnce(t *testing.T) {
	db := openDB(t, "")
	a := plainApp(t, db, foundation.Options{})
	a.Router.Group("/lama", func(g *router.Router) {
		g.Use(auth.Track(db))
		loginRoutes(g)
	})
	ran := 0
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := database.TrackQueries(r.Context())
		a.Handler().ServeHTTP(w, r.WithContext(ctx))
		ran = 0
		for _, n := range database.QueryCounts(ctx) {
			ran += n
		}
	})
	b := newBrowser(h)
	b.get("/in")
	queries := func(path string) int {
		if w := b.get(path); w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return ran
	}
	if n := queries("/me"); n != 1 {
		t.Errorf("/me: %d queries, want 1", n)
	}
	if n := queries("/lama/me"); n != 1 {
		t.Errorf("under auth.Track: %d queries, want 1", n)
	}
	if newBrowser(h).get("/me"); ran != 0 {
		t.Errorf("a guest: %d queries, want 0", ran)
	}
	if deviceCount(t, db) != 1 {
		t.Errorf("%d devices, want 1", deviceCount(t, db))
	}
	if b.get("/lama/out"); b.get("/me").Code != 401 {
		t.Error("logout under auth.Track")
	}
}

// An app that has not run the new migration keeps working as before, with
// one line in the log.
func TestDefaultTrackingWithoutItsTable(t *testing.T) {
	db := openDB(t, "")
	if _, err := db.Exec(context.Background(), "DROP TABLE user_sessions"); err != nil {
		t.Fatal(err)
	}
	log := &bytes.Buffer{}
	b := newBrowser(plainApp(t, db, foundation.Options{Logger: slog.New(slog.NewTextHandler(log, nil))}).Handler())
	b.get("/in")
	for range 3 {
		if b.get("/me").Code != 200 {
			t.Fatal("not logged in")
		}
	}
	b.get("/out")
	if b.get("/me").Code != 401 {
		t.Fatal("logout")
	}
	if n := strings.Count(log.String(), "arves migrate"); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, log)
	}
}

func TestUntrackedAppKeepsNoDevices(t *testing.T) {
	db := openDB(t, "")
	b := newBrowser(plainApp(t, db, foundation.Options{Untracked: true}).Handler())
	b.get("/in")
	if b.get("/me").Code != 200 || deviceCount(t, db) != 0 {
		t.Errorf("devices: %d", deviceCount(t, db))
	}
}

// Pages outside a group with an idle timeout must not wake up an idle device.
func TestIdleDeviceStaysIdleOutsideItsGroup(t *testing.T) {
	db := openDB(t, "")
	a := plainApp(t, db, foundation.Options{})
	a.Router.Group("/admin", func(g *router.Router) {
		g.Use(auth.TrackWith(db, auth.TrackOptions{IdleTimeout: time.Hour}))
		loginRoutes(g)
	})
	b := newBrowser(a.Handler())
	b.get("/admin/in")
	seen := func(ago time.Duration) {
		if _, err := database.For[auth.Device](db).Update(context.Background(), map[string]any{"last_seen_at": time.Now().UTC().Add(-ago)}); err != nil {
			t.Fatal(err)
		}
	}
	seen(30 * time.Minute)
	b.get("/me")
	d, err := database.For[auth.Device](db).First(context.Background())
	if err != nil || time.Since(d.LastSeen) > time.Minute {
		t.Fatalf("activity within the hour must count: %v %v", d.LastSeen, err)
	}
	seen(2 * time.Hour)
	b.get("/me")
	b.get("/me")
	if w := b.get("/admin/me"); w.Code == 200 {
		t.Fatal("idle for two hours and still in the admin group")
	}
	if w := b.get("/admin/me"); w.Code != 401 || deviceCount(t, db) != 0 {
		t.Fatalf("%d, %d devices", w.Code, deviceCount(t, db))
	}
}
