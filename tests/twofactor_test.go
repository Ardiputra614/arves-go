package tests

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/web"
)

func init() { auth.RegisterTwoFactorMigrations() }

func enable2FA(t *testing.T, db *database.DB, id int64) (secret string, recovery []string) {
	t.Helper()
	ctx := context.Background()
	secret, err := auth.SetupTwoFactor(ctx, db, id)
	if err != nil || secret == "" {
		t.Fatalf("setup %q, %v", secret, err)
	}
	if again, _ := auth.SetupTwoFactor(ctx, db, id); again != secret {
		t.Fatal("reloading the setup page changed the secret")
	}
	if on, _ := auth.TwoFactorOn(ctx, db, id); on {
		t.Fatal("on before the first code")
	}
	if _, ok, _ := auth.EnableTwoFactor(ctx, db, id, "000000x"); ok {
		t.Fatal("a wrong code turned it on")
	}
	// the code of the step before, so the current one is still unused
	code, _ := auth.TOTPCode(secret, time.Now().Add(-30*time.Second))
	recovery, ok, err := auth.EnableTwoFactor(ctx, db, id, code)
	if err != nil || !ok || len(recovery) != 8 {
		t.Fatalf("enable %v %v %d", ok, err, len(recovery))
	}
	if s, _ := auth.SetupTwoFactor(ctx, db, id); s != "" {
		t.Fatal("the secret can be read again after it is on")
	}
	return secret, recovery
}

func TestTwoFactorCodesWorkOnce(t *testing.T) {
	db := openDB(t, "")
	newApp(t) // sets the key for encrypted columns
	ctx := context.Background()
	secret, recovery := enable2FA(t, db, 7)

	var raw string
	if err := db.SQL().QueryRow("SELECT secret FROM user_two_factors").Scan(&raw); err != nil || strings.Contains(raw, secret) {
		t.Fatalf("the secret is not encrypted: %q %v", raw, err)
	}
	code, _ := auth.TOTPCode(secret, time.Now())
	if ok, err := auth.CheckTwoFactor(ctx, db, 7, code); !ok || err != nil {
		t.Fatalf("right code: %v %v", ok, err)
	}
	if ok, _ := auth.CheckTwoFactor(ctx, db, 7, code); ok {
		t.Fatal("the same code worked twice")
	}
	if ok, err := auth.CheckTwoFactor(ctx, db, 7, strings.ToLower(recovery[0])); !ok || err != nil {
		t.Fatalf("recovery code: %v %v", ok, err)
	}
	if ok, _ := auth.CheckTwoFactor(ctx, db, 7, recovery[0]); ok {
		t.Fatal("the same recovery code worked twice")
	}
	if n, _ := auth.RecoveryLeft(ctx, db, 7); n != 7 {
		t.Fatalf("%d recovery codes left", n)
	}
	if ok, _ := auth.CheckTwoFactor(ctx, db, 8, recovery[1]); ok {
		t.Fatal("a code of another user worked")
	}
	if err := auth.DisableTwoFactor(ctx, db, 7); err != nil {
		t.Fatal(err)
	}
	if on, _ := auth.TwoFactorOn(ctx, db, 7); on {
		t.Fatal("still on")
	}
}

func TestTwoFactorStopsGuessing(t *testing.T) {
	db := openDB(t, "")
	newApp(t)
	ctx := context.Background()
	_, recovery := enable2FA(t, db, 7)
	for i := range 5 {
		if ok, err := auth.CheckTwoFactor(ctx, db, 7, "wrong"); ok || err != nil {
			t.Fatalf("try %d: %v %v", i, ok, err)
		}
	}
	if ok, err := auth.CheckTwoFactor(ctx, db, 7, recovery[0]); ok || !errors.Is(err, auth.ErrTwoFactorPaused) {
		t.Fatalf("after 5 wrong codes: %v %v", ok, err)
	}
	if _, err := db.SQL().Exec("UPDATE user_two_factors SET paused_until = ?", time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if ok, err := auth.CheckTwoFactor(ctx, db, 7, recovery[0]); !ok || err != nil {
		t.Fatalf("after the pause: %v %v", ok, err)
	}
}

func TestTwoFactorCodeUsedAtTheSameTime(t *testing.T) {
	db := openDB(t, "")
	newApp(t)
	_, recovery := enable2FA(t, db, 7)
	var wins atomic.Int64
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if ok, _ := auth.CheckTwoFactor(context.Background(), db, 7, recovery[0]); ok {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() > 1 {
		t.Fatalf("one code logged in %d times", wins.Load())
	}
}

func TestPendingTwoFactorIsNotALogin(t *testing.T) {
	a := newApp(t)
	a.Router.Get("/password", func(c *web.Context) error { auth.BeginTwoFactor(c, 7, time.Hour); return c.Text(200, "ok") })
	a.Router.Get("/finish", func(c *web.Context) error {
		if !auth.FinishTwoFactor(c) {
			return c.Text(403, "no")
		}
		return c.Text(200, "ok")
	})
	a.Router.Get("/me", func(c *web.Context) error {
		_, wait := auth.PendingTwoFactor(c)
		if auth.LoggedIn(c) {
			return c.Text(200, "in")
		} else if wait {
			return c.Text(200, "waiting")
		}
		return c.Text(200, "guest")
	})
	b := newBrowser(a.Handler())
	if w := b.get("/finish"); w.Code != 403 {
		t.Fatalf("finish without a password: %d", w.Code)
	}
	b.get("/password")
	if got := b.get("/me").Body.String(); got != "waiting" {
		t.Fatalf("after the password: %q", got)
	}
	b.get("/finish")
	if got := b.get("/me").Body.String(); got != "in" {
		t.Fatalf("after the code: %q", got)
	}
}
