package tests

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/arvestest"
	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/web"
)

func TestRememberMe(t *testing.T) {
	a := newApp(t)
	a.Router.Get("/in", func(c *web.Context) error { auth.Login(c, 1); return c.Text(200, "ok") })
	a.Router.Get("/stay", func(c *web.Context) error {
		auth.Login(c, 1)
		auth.Remember(c, 30*24*time.Hour)
		return c.Text(200, "ok")
	})
	c := arvestest.New(t, a.Handler())
	short := c.Get("/in").Header.Get("Set-Cookie")
	long := c.Get("/stay").Header.Get("Set-Cookie")
	if !strings.Contains(short, "Max-Age=7200") || !strings.Contains(long, "Max-Age=2592000") {
		t.Fatalf("cookie lifetimes:\n%s\n%s", short, long)
	}
}

func TestResetLinkWorksOnce(t *testing.T) {
	a := newApp(t)
	link := auth.ResetURL(a.Keys, "https://toko.test", 5, "$2a$hash-lama", time.Hour)
	r := httptest.NewRequest("GET", strings.TrimPrefix(link, "https://toko.test"), nil)
	if !auth.CheckResetLink(a.Keys, r, 5, "$2a$hash-lama") {
		t.Fatal("valid link refused")
	}
	if auth.CheckResetLink(a.Keys, r, 5, "$2a$hash-baru") {
		t.Fatal("link still works after the password changed")
	}
}

func TestRecoveryCodes(t *testing.T) {
	plain, hashes := auth.RecoveryCodes(8)
	if len(plain) != 8 || len(plain[0]) != 11 || plain[0][5] != '-' {
		t.Fatalf("codes: %v", plain)
	}
	rest, ok := auth.UseRecoveryCode(hashes, strings.ToLower(strings.ReplaceAll(plain[3], "-", "")))
	if !ok || len(rest) != 7 {
		t.Fatal("code with other case and no dash refused")
	}
	if _, ok := auth.UseRecoveryCode(rest, plain[3]); ok {
		t.Fatal("a code worked twice")
	}
}

func TestPasswordConfirmed(t *testing.T) {
	a := newApp(t)
	a.Router.Get("/in", func(c *web.Context) error { auth.Login(c, 1); return c.Text(200, "ok") })
	a.Router.Get("/confirm", func(c *web.Context) error { auth.ConfirmPassword(c); return c.Redirect(auth.Intended(c, "/")) })
	a.Router.Group("/danger", func(g *router.Router) {
		g.Use(auth.PasswordConfirmed("/confirm", time.Hour))
		g.Get("/", func(c *web.Context) error { return c.Text(200, "deleted") })
	})
	c := arvestest.New(t, a.Handler())
	c.Get("/in")
	c.Get("/danger/").AssertRedirect("/confirm")
	c.Get("/confirm").AssertRedirect("/danger/")
	c.Get("/danger/").AssertOK().AssertSee("deleted")
}

func TestDevicesAndLogoutOthers(t *testing.T) {
	db := openDB(t, "")
	a := newApp(t)
	a.Router.Group("", func(g *router.Router) {
		g.Use(auth.Track(db))
		g.Get("/in", func(c *web.Context) error { auth.Login(c, 9); return c.Text(200, "ok") })
		g.Get("/me", func(c *web.Context) error {
			if !auth.LoggedIn(c) {
				return c.Text(401, "out")
			}
			list, err := auth.Devices(c, db)
			if err != nil {
				return err
			}
			cur := 0
			for _, d := range list {
				if d.Current {
					cur++
				}
			}
			return c.JSON(200, map[string]int{"devices": len(list), "current": cur})
		})
		g.Get("/others", func(c *web.Context) error {
			n, err := auth.LogoutOthers(c, db)
			if err != nil {
				return err
			}
			return c.JSON(200, map[string]int64{"removed": n})
		})
	})
	laptop, phone := arvestest.New(t, a.Handler()), arvestest.New(t, a.Handler())
	laptop.Get("/in")
	laptop.Get("/me")
	phone.Get("/in")
	phone.Get("/me")
	laptop.Get("/me").AssertOK().AssertSee(`"devices":2`, `"current":1`)
	laptop.Get("/others").AssertSee(`"removed":1`)
	phone.Get("/me").AssertStatus(303)
	phone.Get("/me").AssertStatus(401)
	laptop.Get("/me").AssertSee(`"devices":1`)
}
