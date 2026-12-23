package tests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/web"
)

type visitor struct {
	h       http.Handler
	ip      string
	cookies map[string]*http.Cookie
}

func (v *visitor) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	req.RemoteAddr = v.ip + ":1234"
	for _, c := range v.cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	v.h.ServeHTTP(w, req)
	for _, c := range w.Result().Cookies() {
		v.cookies[c.Name] = c
	}
	return w
}

// login answers 200 in, 401 wrong password, 429 too many tries.
func (v *visitor) login(email, password string) int {
	return v.get("/login?e=" + email + "&p=" + password).Code
}

// guarded is an app with one account, budi@x.test with password "benar".
func guarded(t *testing.T, o auth.GuardOptions) func(ip string) *visitor {
	t.Helper()
	g := auth.NewGuard(o)
	a := newApp(t)
	a.Router.Get("/login", func(c *web.Context) error {
		if g.Allow(c, c.Query("e")) > 0 {
			return c.Text(429, "wait")
		}
		if strings.ToLower(c.Query("e")) != "budi@x.test" || c.Query("p") != "benar" {
			return c.Text(401, "wrong")
		}
		g.Passed(c, c.Query("e"))
		auth.Login(c, 7)
		return c.Text(200, "in")
	})
	a.Router.Get("/logout", func(c *web.Context) error { auth.Logout(c); return c.Text(200, "out") })
	a.Router.Get("/reset", func(c *web.Context) error { g.Passed(c, "budi@x.test"); return c.Text(200, "saved") })
	a.Router.Get("/confirm", func(c *web.Context) error {
		if g.AllowUser(c) > 0 {
			return c.Text(429, "wait")
		}
		if c.Query("p") != "benar" {
			return c.Text(401, "wrong")
		}
		g.PassedUser(c)
		return c.Text(200, "ok")
	})
	h := a.Handler()
	return func(ip string) *visitor { return &visitor{h: h, ip: ip, cookies: map[string]*http.Cookie{}} }
}

func TestGuardStopsGuessingFromManyAddresses(t *testing.T) {
	from := guarded(t, auth.GuardOptions{Tries: 5, AccountTries: 20})
	wrong := 0
	for i := range 200 {
		switch code := from(fmt.Sprintf("10.0.%d.1", i)).login("budi@x.test", "tebak"); code {
		case 401:
			wrong++
		case 429:
		default:
			t.Fatal(code)
		}
	}
	if wrong != 20 {
		t.Fatalf("200 addresses got %d guesses, want 20", wrong)
	}
	if code := from("10.9.9.9").login("lain@x.test", "tebak"); code != 401 {
		t.Errorf("another account must not be affected: %d", code)
	}
	if code := from("10.9.9.9").login("%20BUDI@x.test%20", "tebak"); code != 429 {
		t.Errorf("the same email in capitals got around the limit: %d", code)
	}
}

// Someone who knows the email must not be able to keep the owner out.
func TestGuardDoesNotLockTheOwnerOut(t *testing.T) {
	from := guarded(t, auth.GuardOptions{Tries: 5, AccountTries: 20})
	owner := from("10.1.1.1")
	if owner.login("budi@x.test", "benar") != 200 {
		t.Fatal("first login")
	}
	owner.get("/logout")

	one := from("10.6.6.6")
	for range 500 {
		one.login("budi@x.test", "tebak")
	}
	if code := one.login("budi@x.test", "benar"); code != 429 {
		t.Errorf("the attacker's own network must be stopped: %d", code)
	}
	if code := from("10.2.2.2").login("budi@x.test", "benar"); code != 200 {
		t.Errorf("one attacker locked the account for a new browser elsewhere: %d", code)
	}

	for i := range 100 {
		from(fmt.Sprintf("10.7.%d.1", i)).login("budi@x.test", "tebak")
	}
	if code := from("10.3.3.3").login("budi@x.test", "tebak"); code != 429 {
		t.Fatalf("the account limit was not reached: %d", code)
	}
	if code := owner.login("budi@x.test", "benar"); code != 200 {
		t.Errorf("many attackers locked out the owner's own browser: %d", code)
	}
}

func TestGuardKnownBrowserHasItsOwnLimit(t *testing.T) {
	from := guarded(t, auth.GuardOptions{Tries: 5, AccountTries: 20})
	b := from("10.1.1.1")
	b.login("budi@x.test", "benar")
	codes := map[int]int{}
	for i := range 30 {
		b.ip = fmt.Sprintf("10.8.%d.1", i) // moving around does not help
		codes[b.login("budi@x.test", "tebak")]++
	}
	if codes[401] != 5 || codes[429] != 25 {
		t.Errorf("known browser: %v, want 5 guesses", codes)
	}
	forged := from("10.5.5.5")
	forged.cookies["arves_known"] = &http.Cookie{Name: "arves_known", Value: "palsu"}
	if code := forged.login("budi@x.test", "tebak"); code != 401 {
		t.Errorf("a made-up cookie: %d", code)
	}
	// The cookie of one account is worth nothing for another.
	b.ip = "10.1.1.1"
	for range 5 {
		b.login("lain@x.test", "tebak")
	}
	if code := b.login("lain@x.test", "tebak"); code != 429 {
		t.Errorf("another account from this browser: %d", code)
	}
}

func TestGuardCountsOnlyWrongPasswords(t *testing.T) {
	from := guarded(t, auth.GuardOptions{Tries: 3, AccountTries: 4})
	for i := range 20 { // many people sharing one account, or one busy tester
		if code := from(fmt.Sprintf("10.1.%d.1", i%2)).login("budi@x.test", "benar"); code != 200 {
			t.Fatalf("login %d: %d", i, code)
		}
	}
	for i := range 10 {
		from(fmt.Sprintf("10.4.%d.1", i)).login("budi@x.test", "tebak")
	}
	b := from("10.1.0.1")
	if b.login("budi@x.test", "benar") != 429 {
		t.Fatal("the limit was not reached")
	}
	b.get("/reset") // a new password by email lets the owner in at once
	if code := b.login("budi@x.test", "benar"); code != 200 {
		t.Errorf("after a password reset: %d", code)
	}
}

func TestGuardParallelGuessesShareTheLimit(t *testing.T) {
	from := guarded(t, auth.GuardOptions{Tries: 5})
	var wg sync.WaitGroup
	var mu sync.Mutex
	codes := map[int]int{}
	for range 50 {
		wg.Go(func() {
			code := from("10.1.1.1").login("budi@x.test", "tebak")
			mu.Lock()
			codes[code]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if codes[401] != 5 {
		t.Errorf("%v, want 5 guesses", codes)
	}
}

func TestGuardConfirmPassword(t *testing.T) {
	from := guarded(t, auth.GuardOptions{Tries: 5})
	b := from("10.1.1.1")
	b.login("budi@x.test", "benar")
	for i := range 5 {
		b.ip = fmt.Sprintf("10.2.%d.1", i)
		if code := b.get("/confirm?p=tebak").Code; code != 401 {
			t.Fatalf("try %d: %d", i, code)
		}
	}
	if code := b.get("/confirm?p=benar").Code; code != 429 {
		t.Errorf("a stolen session may guess the password without end: %d", code)
	}
}

type brokenStore struct{}

func (brokenStore) Hit(context.Context, string, time.Duration) (int64, time.Duration, error) {
	return 0, 0, errors.New("down")
}

func TestGuardStillCountsWhenTheStoreIsDown(t *testing.T) {
	from := guarded(t, auth.GuardOptions{Tries: 2, Store: brokenStore{}})
	b := from("10.1.1.1")
	if a, c, d := b.login("budi@x.test", "x"), b.login("budi@x.test", "x"), b.login("budi@x.test", "x"); a != 401 || c != 401 || d != 429 {
		t.Errorf("%d %d %d", a, c, d)
	}
}

func TestGuardWindowEnds(t *testing.T) {
	from := guarded(t, auth.GuardOptions{Tries: 1, Window: 50 * time.Millisecond, Store: middleware.MemoryRateStore()})
	b := from("10.1.1.1")
	b.login("budi@x.test", "x")
	if b.login("budi@x.test", "x") != 429 {
		t.Fatal("no limit")
	}
	time.Sleep(60 * time.Millisecond)
	if code := b.login("budi@x.test", "x"); code != 401 {
		t.Errorf("after the window: %d", code)
	}
	if got := auth.TooManyTries(61 * time.Second); !strings.Contains(got, "2") {
		t.Error(got)
	}
}
