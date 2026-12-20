package tenant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFromSubdomain(t *testing.T) {
	r := FromSubdomain("toko.app")
	for host, want := range map[string]string{
		"acme.toko.app": "acme", "ACME.toko.app:8080": "acme", "toko.app": "", "a.b.toko.app": "",
		"acme.toko.app.evil.test": "", "eviltoko.app": "", "acme.other.app": "",
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = host
		if got := r(req); got != want {
			t.Errorf("%s: got %q want %q", host, got, want)
		}
	}
}

func TestMiddleware(t *testing.T) {
	var seen string
	h := Middleware(FromHeader("X-Tenant"), func(r *http.Request, id string) bool { return id != "terlarang" })(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen, _ = ID(r.Context()) }))
	for header, code := range map[string]int{"acme": 200, "": 404, "../etc": 404, "a b": 404, "terlarang": 403} {
		seen = ""
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("X-Tenant", header)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Errorf("%q: status %d want %d", header, w.Code, code)
		}
		if code == 200 && seen != header {
			t.Errorf("%q: handler saw tenant %q", header, seen)
		}
		if code != 200 && seen != "" {
			t.Errorf("%q: the handler must not run", header)
		}
	}
}

func TestKeyAndPath(t *testing.T) {
	ctx := With(context.Background(), "acme")
	if Key(ctx, "stats") != "tenant:acme:stats" || Key(context.Background(), "stats") != "shared:stats" {
		t.Fatal("cache keys must be kept apart per tenant")
	}
	if Path(ctx, "/invoices/1.pdf") != "tenants/acme/invoices/1.pdf" || Path(context.Background(), "a") != "shared/a" {
		t.Fatal("storage paths must be kept apart per tenant")
	}
	if _, ok := ID(With(context.Background(), "../x")); ok {
		t.Fatal("an invalid id must not become the tenant")
	}
}
