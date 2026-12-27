package realtime

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Ardiputra614/arves-go/tenant"
	"github.com/Ardiputra614/arves-go/web"
)

func TestTenantChannelsStayInTheirTenant(t *testing.T) {
	h := NewHub()
	at := func(id string) *web.Context {
		r := httptest.NewRequest("GET", "/", nil)
		if id != "" {
			r = r.WithContext(tenant.With(context.Background(), id))
		}
		return web.NewContext(nil, httptest.NewRecorder(), r)
	}
	for _, ch := range []string{"tenant.acme.orders", "private-tenant.acme.orders", "presence-tenant.acme.room", TenantChannel(at("acme").Context(), "orders")} {
		if !h.tenantAllowed(at("acme"), ch, true) {
			t.Errorf("%s: its own tenant", ch)
		}
		if h.tenantAllowed(at("beta"), ch, true) || h.tenantAllowed(at(""), ch, true) || h.tenantAllowed(at("acme"), ch, false) {
			t.Errorf("%s: open to others", ch)
		}
	}
	h.CrossTenant = func(*web.Context) bool { return true }
	if !h.tenantAllowed(at(""), "tenant.acme.orders", true) || h.tenantAllowed(at("beta"), "tenant.acme.orders", true) {
		t.Error("CrossTenant is only for requests without a tenant of their own")
	}
}

func TestStreamsPerClientAreLimited(t *testing.T) {
	h := NewHub()
	h.MaxPerClient, h.MaxConnections = 2, 3
	client := func(ip string) *web.Context {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = ip + ":1"
		return web.NewContext(&web.Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, httptest.NewRecorder(), r)
	}
	first, ok1 := h.take(client("1.1.1.1"))
	_, ok2 := h.take(client("1.1.1.1"))
	if _, ok := h.take(client("1.1.1.1")); !ok1 || !ok2 || ok {
		t.Fatal("two streams per client")
	}
	if _, ok := h.take(client("2.2.2.2")); !ok {
		t.Fatal("another client")
	}
	if _, ok := h.take(client("3.3.3.3")); ok {
		t.Fatal("three streams in all")
	}
	first()
	if _, ok := h.take(client("1.1.1.1")); !ok {
		t.Fatal("a closed stream frees its place")
	}
	// the handler answers 429 over the limit
	err := h.Handler(nil)(func() *web.Context {
		c := client("1.1.1.1")
		c.Request.URL.RawQuery = "channel=news"
		return c
	}())
	if e, ok := err.(*web.HTTPError); !ok || e.Status != http.StatusTooManyRequests {
		t.Fatalf("want 429, got %v", err)
	}
}
