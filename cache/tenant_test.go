package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/tenant"
)

func TestTenantCacheKeepsTenantsApart(t *testing.T) {
	mem := NewMemory()
	c := ForTenant(mem)
	a := tenant.With(context.Background(), "acme")
	b := tenant.With(context.Background(), "beta")
	if err := c.Set(a, "stats", []byte("A"), time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := c.Get(b, "stats"); ok {
		t.Fatal("tenant beta read tenant acme's cache")
	}
	if v, ok, _ := c.Get(a, "stats"); !ok || string(v) != "A" {
		t.Fatalf("tenant acme: %q %v", v, ok)
	}
	if _, ok, _ := mem.Get(a, "stats"); ok {
		t.Fatal("the shared key must not hold tenant data")
	}
	if err := c.Delete(b, "stats"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := c.Get(a, "stats"); !ok {
		t.Fatal("tenant beta deleted tenant acme's key")
	}
	// Without a tenant nothing is read or written.
	if _, _, err := c.Get(context.Background(), "stats"); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("no tenant get: %v", err)
	}
	if err := c.Set(context.Background(), "x", []byte("x"), time.Minute); !errors.Is(err, ErrNoTenant) {
		t.Fatalf("no tenant set: %v", err)
	}
	n := 0
	v, err := Remember(context.Background(), c, "k", time.Minute, func() (int, error) { n++; return 7, nil })
	if err != nil || v != 7 || mem.Len() != 1 {
		t.Fatalf("Remember without tenant must compute and cache nothing: %v %v len=%d", v, err, mem.Len())
	}
}
