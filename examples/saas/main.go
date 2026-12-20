// Saas is a small multi-tenant API that shows the production hardening
// features working together: tenants from a header checked against
// membership, products kept per tenant, API tokens with scopes bound to one
// tenant, "log out every device", and a rate limit that Redis can share
// between servers.
//
//	cd examples/saas
//	DB_CONNECTION=sqlite DB_DSN=file:saas.db go run .
//
// Then: curl -H "X-Tenant: 1" -H "Authorization: Bearer <token>" localhost:8080/api/products
package main

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/redis"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/tenant"
	"github.com/Ardiputra614/arves-go/web"
)

// Product belongs to one tenant: every query is limited to it.
type Product struct {
	database.Model
	database.BelongsToTenant
	Name  string `db:"name" json:"name" validate:"required,max=80"`
	Price int64  `db:"price" json:"price" validate:"min=0"`
}

// Member says which user may use which tenant.
type Member struct {
	database.Model
	UserID   int64 `db:"user_id"`
	TenantID int64 `db:"tenant_id"`
}

func init() {
	auth.RegisterMigrations()
	migrate.Register("2026_12_20_000001_create_saas_tables",
		func(s *migrate.Schema) error {
			for name, fn := range map[string]func(t *migrate.Table){
				"products": func(t *migrate.Table) {
					t.ID()
					t.TenantID()
					t.String("name", 80)
					t.BigInteger("price")
					t.Timestamps()
				},
				"members": func(t *migrate.Table) {
					t.ID()
					t.BigInteger("user_id").Index()
					t.BigInteger("tenant_id")
					t.Timestamps()
				},
				"api_tokens": func(t *migrate.Table) {
					t.ID()
					t.BigInteger("user_id").Index()
					t.String("name")
					t.String("token_hash", 64).Unique()
					t.Text("scopes").Nullable()
					t.String("tenant", 64).Nullable()
					t.DateTime("last_used_at").Nullable()
					t.DateTime("expires_at").Nullable()
					t.Timestamps()
				},
			} {
				if err := s.Create(name, fn); err != nil {
					return err
				}
			}
			return nil
		},
		func(s *migrate.Schema) error {
			for _, t := range []string{"api_tokens", "members", "products"} {
				if err := s.DropIfExists(t); err != nil {
					return err
				}
			}
			return nil
		})
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		errs.Exit(err)
	}
	app, err := foundation.New(cfg, foundation.Options{})
	if err != nil {
		errs.Exit(err)
	}
	var rate middleware.RateStore
	if addr := os.Getenv("REDIS_ADDR"); addr != "" {
		r := redis.New(redis.Options{Addr: addr})
		rate = middleware.RedisRateStore(r, "saas")
		app.HealthCheck("redis", r.Ping)
	}
	Routes(app, app.DB, rate)
	errs.Exit(app.Run())
}

// isMember is the trusted check behind the tenant header: a user may only
// use tenants they belong to, whatever header they send.
func isMember(db *database.DB) func(r *http.Request, id string) bool {
	return func(r *http.Request, id string) bool {
		uid := auth.ID(web.NewContext(nil, nil, r))
		tid, err := strconv.ParseInt(id, 10, 64)
		if uid == 0 || err != nil {
			return false
		}
		ok, err := database.For[Member](db).Where("user_id", uid).Where("tenant_id", tid).Exists(r.Context())
		return err == nil && ok
	}
}

// Routes adds the API. rate may be nil (memory, per server).
func Routes(app *foundation.App, db *database.DB, rate middleware.RateStore) {
	app.Router.Group("/api", func(api *router.Router) {
		// The token logs the user in; the membership check needs that user.
		api.Use(auth.Bearer(db), auth.Required(""),
			tenant.Middleware(tenant.FromHeader("X-Tenant"), isMember(db)),
			middleware.RateLimitWith(middleware.RateOptions{
				Name: "api", Limit: 300, Window: time.Minute, Store: rate,
				Key: auth.RateKey, OnStoreError: middleware.RateFailLocal,
			}))
		api.Group("/products", func(g *router.Router) {
			g.Use(auth.ResourceScopes("products"))
			g.Get("/", func(c *web.Context) error {
				list, err := database.For[Product](db).OrderBy("id").Get(c.Context())
				if err != nil {
					return err
				}
				return c.JSON(200, list)
			})
			g.Post("/", func(c *web.Context) error {
				var p Product
				if err := c.Bind(&p); err != nil {
					return err
				}
				p.TenantID = 0 // never from the request: the query builder fills it
				if err := database.For[Product](db).Create(c.Context(), &p); err != nil {
					return err
				}
				return c.JSON(201, p)
			})
		})
	})
}

// LockAccount logs a user out everywhere and revokes their tokens, for an
// admin action or a password change.
func LockAccount(ctx context.Context, db *database.DB, userID int64) error {
	if err := auth.LogoutEverywhere(ctx, db, userID); err != nil {
		return err
	}
	_, err := auth.RevokeTokens(ctx, db, userID)
	return err
}
