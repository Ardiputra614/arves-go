package auth

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/tenant"
	"github.com/Ardiputra614/arves-go/web"
)

// TokenOptions describes a new API token.
type TokenOptions struct {
	Name string
	// TTL makes the token expire; 0 never expires (revoke it instead).
	TTL time.Duration
	// Scopes the token may use, such as "products:read" or "orders:write".
	// "products:*" covers every scope of products, and "*" every scope; give
	// those only on purpose. A token without scopes passes no RequireScopes.
	Scopes []string
	// Tenant binds the token to one tenant: it is refused on requests of
	// any other tenant, and on requests without a tenant.
	Tenant string
}

// ErrBadScope means a scope name is not allowed.
var ErrBadScope = errors.New("auth: a scope is a name like products:read (letters, digits, _ . -), resource:* or *")

var validScope = regexp.MustCompile(`^(\*|[a-z0-9_.-]{1,64}(:([a-z0-9_.-]{1,64}|\*))?)$`)

// IssueTokenWith makes a token with scopes, an expiry and an optional tenant,
// and returns it in plain text once. Only its SHA-256 hash is stored.
//
//	plain, err := auth.IssueTokenWith(ctx, db, user.ID, auth.TokenOptions{
//	    Name: "kasir", TTL: 90 * 24 * time.Hour, Scopes: []string{"products:read", "transactions:write"},
//	})
func IssueTokenWith(ctx context.Context, db *database.DB, userID int64, o TokenOptions) (string, error) {
	for _, s := range o.Scopes {
		if !validScope.MatchString(s) {
			return "", ErrBadScope
		}
	}
	if o.Tenant != "" && !tenant.Valid(o.Tenant) {
		return "", errors.New("auth: tenant id is not valid")
	}
	plain := "arv_" + secure.RandomToken(32)
	t := Token{UserID: userID, Name: o.Name, Hash: hashToken(plain), Scopes: strings.Join(slices.Compact(slices.Sorted(slices.Values(o.Scopes))), " "), Tenant: o.Tenant}
	if o.TTL > 0 {
		exp := time.Now().Add(o.TTL).UTC()
		t.ExpiresAt = &exp
	}
	return plain, database.For[Token](db).Create(ctx, &t)
}

// Tokens lists a user's tokens, newest first. Hashes are never in the JSON.
func Tokens(ctx context.Context, db *database.DB, userID int64) ([]Token, error) {
	return database.For[Token](db).Where("user_id", userID).OrderBy("id", "desc").Get(ctx)
}

// RevokeTokenID deletes one token of a user by its id, for a "revoke" button
// in a token list. It returns false when the user has no such token.
func RevokeTokenID(ctx context.Context, db *database.DB, userID, id int64) (bool, error) {
	n, err := database.For[Token](db).Where("user_id", userID).Where("id", id).Delete(ctx)
	return n > 0, err
}

// scopeCovers reports whether a granted scope covers the wanted one.
func scopeCovers(granted, want string) bool {
	if granted == "*" || granted == want {
		return true
	}
	res, ok := strings.CutSuffix(granted, ":*")
	return ok && strings.HasPrefix(want, res+":")
}

// TokenCan reports whether the request may use scope. A request logged in
// with a token needs the scope on that token; a browser session is the user
// acting directly, so scopes do not limit it (use the gate for that). Nobody
// logged in may do nothing.
//
// A token bound to a tenant can do nothing on a request of another tenant,
// or of no tenant.
func TokenCan(c *web.Context, scope string) bool {
	if info, ok := c.Request.Context().Value(tokenKey{}).(*tokenInfo); ok {
		if !tokenTenantOK(c, info) {
			return false
		}
		for _, g := range info.scopes {
			if scopeCovers(g, scope) {
				return true
			}
		}
		return false
	}
	return ID(c) != 0
}

func tokenTenantOK(c *web.Context, info *tokenInfo) bool {
	if info.tenant == "" {
		return true
	}
	id, ok := tenant.ID(c.Request.Context())
	return ok && id == info.tenant
}

// ViaToken reports whether the request was logged in with an API token, and
// which one.
func ViaToken(c *web.Context) (id int64, ok bool) {
	info, ok := c.Request.Context().Value(tokenKey{}).(*tokenInfo)
	if !ok {
		return 0, false
	}
	return info.id, true
}

// RequireScopes lets a request through only when it may use every scope
// (see TokenCan). It answers 401 to visitors and 403 with
// error="insufficient_scope" to tokens without the scope.
//
//	api.Group("/products", func(g *router.Router) {
//	    g.Use(auth.RequireScopes("products:write"))
//	    g.Post("/", create)
//	})
//
//go:noinline
func RequireScopes(scopes ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := web.NewContext(nil, w, r)
			if ID(c) == 0 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				http.Error(w, "401 unauthenticated", http.StatusUnauthorized)
				return
			}
			if info, ok := r.Context().Value(tokenKey{}).(*tokenInfo); ok && !tokenTenantOK(c, info) {
				http.Error(w, "403 this token belongs to another tenant", http.StatusForbidden)
				return
			}
			for _, s := range scopes {
				if !TokenCan(c, s) {
					w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="`+strings.Join(scopes, " ")+`"`)
					http.Error(w, "403 this token may not do this", http.StatusForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ResourceScopes needs resource:read for GET, HEAD and OPTIONS, and
// resource:write for every other method, so one line guards a CRUD group:
//
//	api.Group("/products", func(g *router.Router) {
//	    g.Use(auth.ResourceScopes("products"))
//	    g.Get("/", list)
//	    g.Post("/", create)
//	})
//
//go:noinline
func ResourceScopes(resource string) func(http.Handler) http.Handler {
	read, write := RequireScopes(resource+":read"), RequireScopes(resource+":write")
	return func(next http.Handler) http.Handler {
		r, wr := read(next), write(next)
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			switch req.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				r.ServeHTTP(w, req)
			default:
				wr.ServeHTTP(w, req)
			}
		})
	}
}

// RateKey names the client for middleware.RateLimit and RateLimitWith: the
// API token when there is one, else the logged-in user, else the IP. Put it
// after Bearer and Sessions.
//
//	r.Use(middleware.RateLimit(120, time.Minute, auth.RateKey))
func RateKey(r *http.Request) string {
	c := web.NewContext(nil, nil, r)
	if id, ok := ViaToken(c); ok {
		return "token:" + strconv.FormatInt(id, 10)
	}
	if id := ID(c); id != 0 {
		return "user:" + strconv.FormatInt(id, 10)
	}
	return "ip:" + middleware.ClientKey(r)
}

// AddTokenScopes adds the scopes and tenant columns to an api_tokens table
// made before they existed. Call it from a new migration of your app:
//
//	migrate.Register("2026_12_20_000001_add_scopes_to_api_tokens",
//	    auth.AddTokenScopes, auth.DropTokenScopes)
func AddTokenScopes(s *migrate.Schema) error {
	return s.Alter("api_tokens", func(t *migrate.Table) {
		t.Text("scopes").Nullable()
		t.String("tenant", 64).Nullable()
	})
}

// DropTokenScopes undoes AddTokenScopes.
func DropTokenScopes(s *migrate.Schema) error {
	if err := s.DropColumn("api_tokens", "tenant"); err != nil {
		return err
	}
	return s.DropColumn("api_tokens", "scopes")
}
