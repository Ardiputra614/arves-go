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
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/web"
)

const sessionKey = "auth_user_id"

// Hash turns a password into a bcrypt hash for storing.
func Hash(password string) (string, error) {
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
// stops session fixation attacks.
func Login(c *web.Context, userID int64) {
	s := c.Session()
	s.Regenerate()
	s.Put(sessionKey, float64(userID)) // JSON keeps numbers as float64
}

// Logout clears the session.
func Logout(c *web.Context) { c.Session().Regenerate() }

// ID returns the logged-in user's id, or 0. It works for both session and
// token logins.
func ID(c *web.Context) int64 {
	if id, ok := c.Request.Context().Value(tokenUser{}).(int64); ok {
		return id
	}
	s := web.SessionFrom(c.Request.Context())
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

// Guest lets only visitors who are not logged in through, for login and
// register pages. Logged-in users go to home.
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
type Token struct {
	database.Model
	UserID     int64      `db:"user_id"`
	Name       string     `db:"name"`
	Hash       string     `db:"token_hash"`
	LastUsedAt *time.Time `db:"last_used_at"`
	ExpiresAt  *time.Time `db:"expires_at"`
}

// TableName keeps tokens in api_tokens.
func (Token) TableName() string { return "api_tokens" }

type tokenUser struct{}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// IssueToken makes a new token for a user and returns it in plain text.
// Show it to the user once; it cannot be read again.
func IssueToken(ctx context.Context, db *database.DB, userID int64, name string, ttl time.Duration) (string, error) {
	plain := "arv_" + secure.RandomToken(32)
	t := Token{UserID: userID, Name: name, Hash: hashToken(plain)}
	if ttl > 0 {
		exp := time.Now().Add(ttl).UTC()
		t.ExpiresAt = &exp
	}
	return plain, database.For[Token](db).Create(ctx, &t)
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

// ErrBadToken means the token is unknown or expired.
var ErrBadToken = errors.New("auth: token is invalid or expired")

// Bearer reads "Authorization: Bearer arv_..." and logs the user in for this
// request when the token is valid. Pair it with Required("") on API routes.
func Bearer(db *database.DB) func(http.Handler) http.Handler {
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
			t, err := database.For[Token](db).Where("token_hash", hashToken(strings.TrimSpace(plain))).First(r.Context())
			if err != nil || (t.ExpiresAt != nil && time.Now().After(*t.ExpiresAt)) {
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				http.Error(w, "401 invalid token", http.StatusUnauthorized)
				return
			}
			// Write last_used_at at most once a minute, not on every request.
			now := time.Now().UTC()
			if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) > time.Minute {
				database.For[Token](db).Where("id", t.ID).Update(r.Context(), map[string]any{"last_used_at": now})
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenUser{}, t.UserID)))
		})
	}
}
