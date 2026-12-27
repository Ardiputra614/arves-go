// Package auth logs users in with sessions (web) or tokens (API), hashes
// passwords, checks permissions with a gate, and adds two-factor codes.
//
// A user model only needs an ID and a password hash:
//
//	type User struct {
//	    database.Model
//	    Name     string `db:"name"`
//	    Email    string `db:"email"`
//	    Password string `db:"password"` // bcrypt hash, never plain text
//	}
package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/tenant"
	"github.com/Ardiputra614/arves-go/web"
)

const sessionKey = "auth_user_id"

// MaxPassword is the longest password bcrypt takes, in bytes. Letters with
// accents and emoji use more than one byte. Use the rule maxbytes=72 on new
// password fields so people see a message instead of an error page.
const MaxPassword = 72

// ErrPasswordTooLong means the password is longer than MaxPassword bytes.
var ErrPasswordTooLong = errors.New("auth: password is longer than 72 bytes")

// Hash turns a password into a bcrypt hash for storing. It returns
// ErrPasswordTooLong for more than MaxPassword bytes.
func Hash(password string) (string, error) {
	if len(password) > MaxPassword {
		return "", ErrPasswordTooLong
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}

// Check reports whether password matches a hash made by Hash. It takes the
// same time whether the user exists or not when you pass DummyHash for
// unknown users, which hides which emails are registered.
func Check(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// DummyHash is a valid hash to compare against when no user was found.
var DummyHash, _ = Hash("arves-dummy-password")

// Login stores the user id in the session and renews the session, which
// stops session fixation attacks. Under Track the device is recorded at
// once (and an older one dropped when MaxSessions is reached).
func Login(c *web.Context, userID int64) {
	s := c.Session()
	if tr := trackingOf(c); tr != nil {
		tr.forget(c) // the device of a user logged in before, if any
	}
	s.Regenerate()
	s.Put(sessionKey, float64(userID)) // JSON keeps numbers as float64
	if tr := trackingOf(c); tr != nil {
		tr.add(c, userID)
	}
}

// Logout clears the session. Under Track it also removes the device on the
// server, so a copy of the old cookie no longer logs anyone in.
func Logout(c *web.Context) {
	if tr := trackingOf(c); tr != nil {
		tr.forget(c)
	}
	c.Session().Regenerate()
}

// ID returns the logged-in user's id, or 0. It works for both session and
// token logins.
func ID(c *web.Context) int64 {
	if id, ok := c.Request.Context().Value(tokenUser{}).(int64); ok {
		return id
	}
	return sessionUser(c.Request)
}

// sessionUser is the user logged in with the session cookie, or 0.
func sessionUser(r *http.Request) int64 {
	s := web.PeekSession(r.Context())
	if s == nil {
		return 0
	}
	switch v := s.Get(sessionKey).(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	}
	return 0
}

// Check reports whether someone is logged in.
func LoggedIn(c *web.Context) bool { return ID(c) != 0 }

// User loads the logged-in user from the database, or ARV-DB-404.
func User[T any](c *web.Context, db *database.DB) (T, error) {
	return database.For[T](db).Find(c.Context(), ID(c))
}

// Required lets only logged-in users through. Browsers go to loginPath;
// API clients get 401.
//
//go:noinline
func Required(loginPath string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := web.NewContext(nil, w, r)
			if ID(c) != 0 {
				next.ServeHTTP(w, r)
				return
			}
			if strings.Contains(r.Header.Get("Accept"), "application/json") || r.Header.Get("Authorization") != "" || loginPath == "" {
				w.Header().Set("WWW-Authenticate", "Bearer")
				http.Error(w, "401 unauthenticated", http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, loginPath, http.StatusSeeOther)
		})
	}
}

// Active logs out users who may no longer use the app: isActive answers
// false, or the user was deleted (ARV-DB-404). Guests pass, so it can sit on
// every page; combine it with Required where a login is needed. Without it a
// blocked user keeps working until the session ends. Browsers go to
// loginPath; API clients get 403.
//
//	g.Use(auth.Active("/login", func(c *web.Context) (bool, error) {
//	    u, err := auth.User[models.User](c, app.DB)
//	    return u.IsActive, err
//	}))
//
//go:noinline
func Active(loginPath string, isActive func(c *web.Context) (bool, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := web.NewContext(nil, w, r)
			if ID(c) == 0 {
				next.ServeHTTP(w, r)
				return
			}
			ok, err := isActive(c)
			if err != nil && !database.IsNotFound(err) {
				http.Error(w, "500 internal server error", http.StatusInternalServerError)
				return
			}
			if ok && err == nil {
				next.ServeHTTP(w, r)
				return
			}
			if !isTokenLogin(c) {
				Logout(c)
			}
			if strings.Contains(r.Header.Get("Accept"), "application/json") || r.Header.Get("Authorization") != "" || loginPath == "" {
				http.Error(w, "403 account is not active", http.StatusForbidden)
				return
			}
			http.Redirect(w, r, loginPath, http.StatusSeeOther)
		})
	}
}

// Guest lets only visitors who are not logged in through, for login and
// register pages. Logged-in users go to home.
//
//go:noinline
func Guest(home string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ID(web.NewContext(nil, w, r)) != 0 {
				http.Redirect(w, r, home, http.StatusSeeOther)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ---- API tokens ----

// Token is a personal access token. Only its SHA-256 hash is stored.
//
// Scopes and Tenant limit what a token may do (see IssueTokenWith and
// RequireScopes). They need the scopes and tenant columns; apps made before
// these existed add them with AddTokenScopes in a new migration.
type Token struct {
	database.Model
	UserID     int64      `db:"user_id" json:"user_id"`
	Name       string     `db:"name" json:"name"`
	Hash       string     `db:"token_hash" json:"-"`
	Scopes     string     `db:"scopes" json:"scopes"` // space separated, e.g. "products:read orders:write"
	Tenant     string     `db:"tenant" json:"tenant,omitempty"`
	LastUsedAt *time.Time `db:"last_used_at" json:"last_used_at"`
	ExpiresAt  *time.Time `db:"expires_at" json:"expires_at"`
}

// TableName keeps tokens in api_tokens.
func (Token) TableName() string { return "api_tokens" }

// legacyToken is Token without scopes and tenant, so IssueToken keeps
// working on api_tokens tables made before those columns existed.
type legacyToken struct {
	database.Model
	UserID    int64      `db:"user_id"`
	Name      string     `db:"name"`
	Hash      string     `db:"token_hash"`
	ExpiresAt *time.Time `db:"expires_at"`
}

func (legacyToken) TableName() string { return "api_tokens" }

type tokenUser struct{}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// IssueToken makes a new token for a user and returns it in plain text.
// Show it to the user once; it cannot be read again.
//
// The token has no scopes, so routes guarded by RequireScopes refuse it;
// use IssueTokenWith to give scopes.
func IssueToken(ctx context.Context, db *database.DB, userID int64, name string, ttl time.Duration) (string, error) {
	plain := "arv_" + secure.RandomToken(32)
	t := legacyToken{UserID: userID, Name: name, Hash: hashToken(plain)}
	if ttl > 0 {
		exp := time.Now().Add(ttl).UTC()
		t.ExpiresAt = &exp
	}
	return plain, database.For[legacyToken](db).Create(ctx, &t)
}

// RevokeToken deletes a token.
func RevokeToken(ctx context.Context, db *database.DB, plain string) error {
	_, err := database.For[Token](db).Where("token_hash", hashToken(plain)).Delete(ctx)
	return err
}

// RevokeTokens deletes every API token of a user. Call it when the password
// changes or the account is locked, so a stolen token stops working too.
func RevokeTokens(ctx context.Context, db *database.DB, userID int64) (int64, error) {
	return database.For[Token](db).Where("user_id", userID).Delete(ctx)
}

// envInt reads a whole number from the environment, 0 when there is none.
func envInt(key string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(os.Getenv(key)))
	return n
}

// ErrBadToken means the token is unknown or expired.
var ErrBadToken = errors.New("auth: token is invalid or expired")

// tokenInfo is what Bearer learned about the token of a request.
type tokenInfo struct {
	id     int64
	scopes []string
	tenant string // the tenant the token is bound to, or ""
}

type tokenKey struct{}

// Bearer reads "Authorization: Bearer arv_..." and logs the user in for this
// request when the token is valid. Pair it with Required("") on API routes,
// and RequireScopes on routes that need a scope.
//
// A token bound to a tenant (TokenOptions.Tenant) works only on requests of
// that tenant. When tenant.Middleware runs before Bearer, a token of another
// tenant is refused here. When it runs after (because the membership check
// needs the user), the router refuses it right before the handler: with 403
// for another tenant and also when no tenant.Middleware ran at all. A plain
// http.Handler outside the router calls web.CheckGuards itself.
// The token is never written to a log or an error response.
//
// With API_TOKEN_MAX_DAYS set, a token older than that many days is refused,
// also one issued without an expiry.
//
//go:noinline
func Bearer(db *database.DB) func(http.Handler) http.Handler {
	maxAge := time.Duration(envInt("API_TOKEN_MAX_DAYS")) * 24 * time.Hour
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := r.Header.Get("Authorization")
			if len(h) < 7 || !strings.EqualFold(h[:7], "bearer ") {
				next.ServeHTTP(w, r)
				return
			}
			plain := strings.TrimSpace(h[7:])
			if plain == "" {
				next.ServeHTTP(w, r)
				return
			}
			want := hashToken(plain)
			t, err := database.For[Token](db).Where("token_hash", want).First(r.Context())
			if err != nil || subtle.ConstantTimeCompare([]byte(t.Hash), []byte(want)) != 1 ||
				(t.ExpiresAt != nil && time.Now().After(*t.ExpiresAt)) ||
				(maxAge > 0 && time.Since(t.CreatedAt) > maxAge) {
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				http.Error(w, "401 invalid token", http.StatusUnauthorized)
				return
			}
			if t.Tenant != "" {
				if id, ok := tenant.ID(r.Context()); ok && id != t.Tenant {
					w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
					http.Error(w, "403 this token belongs to another tenant", http.StatusForbidden)
					return
				}
			}
			// Write last_used_at at most once a minute, not on every request.
			now := time.Now().UTC()
			if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) > time.Minute {
				database.For[Token](db).Where("id", t.ID).Update(r.Context(), map[string]any{"last_used_at": now})
			}
			ctx := context.WithValue(r.Context(), tokenUser{}, t.UserID)
			ctx = context.WithValue(ctx, tokenKey{}, &tokenInfo{id: t.ID, scopes: strings.Fields(t.Scopes), tenant: t.Tenant})
			r = r.WithContext(ctx)
			if bound := t.Tenant; bound != "" {
				// The tenant may be set by middleware after this one, so the
				// last word is said right before the handler.
				r = web.Guard(r, func(ctx context.Context) error {
					if id, ok := tenant.ID(ctx); !ok || id != bound {
						return web.Abort(http.StatusForbidden, "this token belongs to another tenant")
					}
					return nil
				})
			}
			next.ServeHTTP(w, r)
		})
	}
}
