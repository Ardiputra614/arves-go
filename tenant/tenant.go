// Package tenant tells the rest of the framework which tenant (customer,
// organization, shop) a request belongs to, for SaaS apps where many
// tenants share one database.
//
// The middleware finds the tenant and puts it in the request context. Models
// that embed database.BelongsToTenant are then scoped by the query builder:
// reads, updates and deletes only see that tenant's rows, new rows get its
// id, and a query without a tenant fails instead of reading everyone's data.
//
//	r.Use(web.Sessions(...), tenant.Middleware(tenant.FromSubdomain("toko.app"), func(r *http.Request, id string) bool {
//	    return activeMember(r, id) // logged in, a member, and the tenant is not suspended
//	}))
//
// A public page per tenant, such as a storefront, has no member to check; say
// so with tenant.Public.
//
// Isolation through tenant_id is only as strong as the code that sets it:
// raw SQL (db.Query, db.Exec) is never scoped, and a tenant id must come
// from the server (subdomain, session, a verified token), never from a form
// field the user can change.
package tenant

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/Ardiputra614/arves-go/errs"
)

type ctxKey struct{}

var validID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Valid reports whether id can be a tenant id: 1 to 64 letters, digits,
// "-" or "_". Anything else is refused, so an id can go into a cache key or
// a file path safely.
func Valid(id string) bool { return validID.MatchString(id) }

// With returns ctx carrying tenant id. An invalid id is ignored, so the
// context has no tenant and scoped queries fail closed.
func With(ctx context.Context, id string) context.Context {
	if !Valid(id) {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, id)
}

// ID returns the tenant of ctx, if any.
func ID(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(ctxKey{}).(string)
	return id, ok
}

// Resolver finds the tenant id of a request, or "" when there is none.
type Resolver func(*http.Request) string

// FromSubdomain reads the tenant from the first label of the host under
// base: "acme.toko.app" with base "toko.app" gives "acme". The base itself
// and deeper names ("a.b.toko.app") give no tenant.
func FromSubdomain(base string) Resolver {
	base = "." + strings.ToLower(strings.Trim(base, "."))
	return func(r *http.Request) string {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(host)
		label, ok := strings.CutSuffix(host, base)
		if !ok || strings.Contains(label, ".") {
			return ""
		}
		return label
	}
}

// FromHeader reads the tenant from a request header, for API gateways that
// set it after checking the caller. Never trust a header a browser can send
// without also checking membership in Middleware's allow function.
func FromHeader(name string) Resolver {
	return func(r *http.Request) string { return r.Header.Get(name) }
}

// Middleware puts the tenant of each request into its context. A request
// without a valid tenant gets 404. allow must confirm that the current user
// may use this tenant: that they are a member, that the tenant is active and
// whatever else gives access. A false answer gives 403. Put it after Sessions
// and Bearer so allow can see the logged-in user.
//
// A nil allow refuses every request with 403, because a valid tenant id alone
// proves nothing. For pages that anyone may see use Public.
//
//go:noinline
func Middleware(resolve Resolver, allow func(r *http.Request, id string) bool) func(http.Handler) http.Handler {
	if allow == nil {
		slog.Error(errs.New("ARV-TNT-001").Error())
		allow = func(*http.Request, string) bool { return false }
	}
	return resolveWith(resolve, allow)
}

// Public is Middleware for tenant pages that anyone may see, such as a public
// storefront on a subdomain: it sets the tenant without asking who is calling.
// Never put it in front of routes that read private data or that change data.
//
//go:noinline
func Public(resolve Resolver) func(http.Handler) http.Handler {
	return resolveWith(resolve, func(*http.Request, string) bool { return true })
}

func resolveWith(resolve Resolver, allow func(r *http.Request, id string) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := resolve(r)
			if !Valid(id) {
				http.Error(w, "404 not found", http.StatusNotFound)
				return
			}
			if !allow(r, id) {
				http.Error(w, "403 forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r.WithContext(With(r.Context(), id)))
		})
	}
}

// Key prefixes a cache key with the tenant of ctx, so tenants never read
// each other's cached values: cache.Remember(ctx, store, tenant.Key(ctx, "stats"), ...).
// Without a tenant the key is shared and starts with "shared:".
func Key(ctx context.Context, key string) string {
	if id, ok := ID(ctx); ok {
		return "tenant:" + id + ":" + key
	}
	return "shared:" + key
}

// Path puts a storage file name under the tenant's own folder:
// disk.Put(tenant.Path(ctx, "invoices/12.pdf"), r) writes tenants/ID/invoices/12.pdf.
// Without a tenant it uses shared/. ".." in name cannot leave that folder.
func Path(ctx context.Context, name string) string {
	name = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, "\\", "/")), "/")
	if id, ok := ID(ctx); ok {
		return "tenants/" + id + "/" + name
	}
	return "shared/" + name
}
