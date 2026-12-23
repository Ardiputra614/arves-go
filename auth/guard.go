package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/web"
)

// GuardOptions changes NewGuard. The zero value is fine for most apps.
type GuardOptions struct {
	// Name keeps the counts of different guards apart in a shared Store;
	// default "login".
	Name string
	// Tries is how many wrong passwords one network may type for one account
	// per Window; default 5.
	Tries int
	// AccountTries is how many wrong passwords all networks together may type
	// for one account per Window; default 50. Browsers that logged in to the
	// account before do not count here and are not stopped by it.
	AccountTries int
	// Window is how long wrong passwords count; default 15 minutes.
	Window time.Duration
	// Store shares the counts between servers, such as
	// middleware.RedisRateStore; nil counts in memory, per server. While it
	// fails, this server counts in memory.
	Store middleware.RateStore
}

// Guard limits password guessing per account, on top of a rate limit per IP,
// which an attacker with many addresses gets around. Keep one per app:
//
//	var guard = auth.NewGuard(auth.GuardOptions{})
//
//	if wait := guard.Allow(c, f.Email); wait > 0 {
//	    e := validate.Errors{}
//	    e.Add("email", auth.TooManyTries(wait))
//	    return e
//	}
//	// ... check the password; when it is wrong, return the usual error ...
//	guard.Passed(c, f.Email)
//	auth.Login(c, u.ID)
//
// A limit per account can be turned against its owner: anyone who knows the
// email could lock them out. Three things prevent that. One network is stopped
// after a few tries, and what it tries after that no longer counts for the
// account. A browser that logged in to the account before is remembered in
// a cookie and has a count of its own. And a password reset by email calls
// Passed, which lets that browser in at once.
type Guard struct {
	o     GuardOptions
	local middleware.RateStore
}

// NewGuard makes a guard.
func NewGuard(o GuardOptions) *Guard {
	if o.Name == "" {
		o.Name = "login"
	}
	if o.Tries <= 0 {
		o.Tries = 5
	}
	if o.AccountTries <= 0 {
		o.AccountTries = 50
	}
	if o.Window <= 0 {
		o.Window = 15 * time.Minute
	}
	return &Guard{o: o, local: middleware.MemoryRateStore()}
}

// Allow counts one try to log in to account (the email or user name as typed)
// and returns 0, or how long to wait when there were too many. Call it before
// looking at the password, also for accounts that do not exist, so the answer
// does not tell which ones do.
func (g *Guard) Allow(c *web.Context, account string) time.Duration {
	acct := accountKey(account)
	own, known := g.ownKey(c, acct)
	wait := g.hit(c, own, g.o.Tries)
	if wait == 0 && !known {
		wait = g.hit(c, "account:"+acct, g.o.AccountTries)
	}
	return wait
}

// Passed forgets the wrong tries for account and remembers this browser.
// Call it after the right password, and after a password reset by email.
func (g *Guard) Passed(c *web.Context, account string) {
	acct := accountKey(account)
	own, _ := g.ownKey(c, acct)
	g.clear(c, own)
	g.clear(c, "account:"+acct)
	g.remember(c, acct)
}

// AllowUser is Allow for a page where the logged-in user types their password
// again: Tries per user, from every network together.
func (g *Guard) AllowUser(c *web.Context) time.Duration {
	return g.hit(c, "user:"+strconv.FormatInt(ID(c), 10), g.o.Tries)
}

// PassedUser forgets the wrong tries counted by AllowUser.
func (g *Guard) PassedUser(c *web.Context) {
	g.clear(c, "user:"+strconv.FormatInt(ID(c), 10))
}

// TooManyTries is the message for the user, in the language of APP_LANG.
func TooManyTries(wait time.Duration) string {
	min := max(int(math.Ceil(wait.Minutes())), 1)
	if errs.Lang() == "id" {
		return fmt.Sprintf("terlalu banyak percobaan, coba lagi %d menit lagi", min)
	}
	if min == 1 {
		return "too many tries, try again in 1 minute"
	}
	return fmt.Sprintf("too many tries, try again in %d minutes", min)
}

func accountKey(account string) string { return shortHash(strings.ToLower(strings.TrimSpace(account))) }

// ownKey counts for this browser when it logged in to the account before
// (known), else for its network.
func (g *Guard) ownKey(c *web.Context, acct string) (key string, known bool) {
	if k := g.known(c.Request); k.Account == acct {
		return "browser:" + k.ID, true
	}
	return "net:" + acct + ":" + middleware.ClientKey(c.Request), false
}

func (g *Guard) hit(c *web.Context, key string, limit int) time.Duration {
	n, reset, err := int64(0), time.Duration(0), error(nil)
	if g.o.Store != nil {
		ctx, cancel := context.WithTimeout(c.Context(), 250*time.Millisecond)
		n, reset, err = g.o.Store.Hit(ctx, g.o.Name+":"+key, g.o.Window)
		cancel()
		if err != nil {
			slog.ErrorContext(c.Context(), "auth: the guard's store failed; counting on this server", "name", g.o.Name, "err", err)
		}
	}
	if g.o.Store == nil || err != nil {
		n, reset, _ = g.local.Hit(c.Context(), key, g.o.Window)
	}
	if n <= int64(limit) {
		return 0
	}
	return max(reset, time.Second)
}

func (g *Guard) clear(c *web.Context, key string) {
	if s, ok := g.o.Store.(middleware.RateClearer); ok {
		ctx, cancel := context.WithTimeout(c.Context(), 250*time.Millisecond)
		defer cancel()
		if err := s.Clear(ctx, g.o.Name+":"+key, g.o.Window); err != nil {
			slog.ErrorContext(c.Context(), "auth: the guard's store failed", "name", g.o.Name, "err", err)
		}
	}
	_ = g.local.(middleware.RateClearer).Clear(c.Context(), key, g.o.Window)
}

const (
	knownCookie = "arves_known"
	knownFor    = 180 * 24 * time.Hour
)

// knownBrowser is the encrypted content of the cookie of a browser that
// logged in to an account. It logs nobody in: it only gives that browser its
// own count of tries.
type knownBrowser struct {
	Account string `json:"a"`
	ID      string `json:"i"`
	Expires int64  `json:"e"`
}

func (g *Guard) known(r *http.Request) (k knownBrowser) {
	ck, err := r.Cookie(knownCookie)
	keys := secure.Default()
	if err != nil || keys == nil {
		return k
	}
	raw, err := keys.Decrypt(ck.Value)
	if err != nil || json.Unmarshal(raw, &k) != nil || k.ID == "" || k.Expires < time.Now().Unix() {
		return knownBrowser{}
	}
	return k
}

func (g *Guard) remember(c *web.Context, acct string) {
	keys := secure.Default()
	if keys == nil || web.PeekSession(c.Request.Context()) == nil {
		return // an API client keeps no cookies
	}
	k := g.known(c.Request)
	if k.Account != acct {
		k = knownBrowser{Account: acct, ID: secure.RandomToken(16)}
	}
	k.Expires = time.Now().Add(knownFor).Unix()
	raw, err := json.Marshal(k)
	if err != nil {
		return
	}
	val, err := keys.Encrypt(raw)
	if err != nil {
		return
	}
	http.SetCookie(c.Response, &http.Cookie{
		Name: knownCookie, Value: val, Path: "/", HttpOnly: true, Secure: middleware.IsHTTPS(c.Request),
		SameSite: http.SameSiteLaxMode, MaxAge: int(knownFor.Seconds()),
	})
}
