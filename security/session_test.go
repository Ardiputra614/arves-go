package security_test

import (
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/web"
)

// Without a way to check a login, it must not pass as if it had been checked.
func TestSessionTrackingFailsClosed(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	open := func(name string) (*database.DB, *sql.DB) {
		sqldb, err := sql.Open("sqlite", "file:"+t.Name()+name+"?mode=memory&cache=shared")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { sqldb.Close() })
		d, _ := database.DialectFor("sqlite")
		return database.Wrap("main", sqldb, d), sqldb
	}
	a := app(t) // sessions, no database: nothing tracked yet
	a.Router.Get("/in", func(c *web.Context) error { auth.Login(c, 7); return c.Text(200, "in") })
	a.Router.Get("/me", func(c *web.Context) error { return c.Text(200, "me") })

	missing, _ := open("missing") // no user_sessions table
	broken, raw := open("broken")
	raw.Close() // cannot be asked at all

	for _, c := range []struct {
		name     string
		db       *database.DB
		required bool
		want     int
	}{
		{"missing table, optional", missing, false, 200},
		{"missing table, required", missing, true, 503},
		{"database fails, optional", broken, false, 503},
		{"database fails, required", broken, true, 503},
	} {
		login := &browser{t: t, h: a.Handler(), cookies: map[string]*http.Cookie{}}
		login.do(httptest.NewRequest("GET", "/in", nil))
		h := auth.TrackDefault(func() *database.DB { return c.db }, log, auth.TrackPolicy{Required: c.required})(a.Router)
		// put tracking inside the session middleware, as foundation does
		sessions := web.Sessions(a.Keys, web.SessionOptions{})(h)
		user := &browser{t: t, h: sessions, cookies: login.cookies}
		for i := range 2 {
			if got := user.do(httptest.NewRequest("GET", "/me", nil)).Code; got != c.want {
				t.Errorf("%s, request %d: %d, want %d", c.name, i, got, c.want)
			}
		}
		guest := &browser{t: t, h: sessions, cookies: map[string]*http.Cookie{}}
		if got := guest.do(httptest.NewRequest("GET", "/me", nil)).Code; got != 200 {
			t.Errorf("%s: guests must pass, got %d", c.name, got)
		}
	}
}
