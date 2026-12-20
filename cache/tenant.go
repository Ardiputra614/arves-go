package cache

import (
	"context"
	"errors"
	"time"

	"github.com/Ardiputra614/arves-go/tenant"
)

// ErrNoTenant means a tenant cache was used without a tenant in the context.
var ErrNoTenant = errors.New("cache: this store is per tenant, but the context has no tenant")

// ForTenant wraps a store so every key is kept apart per tenant: the key
// "stats" becomes "tenant:acme:stats" for tenant acme. A context without a
// tenant gets ErrNoTenant (and a miss on Get) instead of a shared key, so
// one tenant's cached data can never be read by another. Keep using the
// plain store for data that really is shared.
//
//	perTenant := cache.ForTenant(app.Cache)
//	stats, err := cache.Remember(ctx, perTenant, "home:stats", time.Minute, load)
func ForTenant(s Store) Store { return tenantStore{s} }

type tenantStore struct{ s Store }

func tenantKey(ctx context.Context, key string) (string, error) {
	if _, ok := tenant.ID(ctx); !ok {
		return "", ErrNoTenant
	}
	return tenant.Key(ctx, key), nil
}

func (t tenantStore) Get(ctx context.Context, key string) ([]byte, bool, error) {
	k, err := tenantKey(ctx, key)
	if err != nil {
		return nil, false, err
	}
	return t.s.Get(ctx, k)
}

func (t tenantStore) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	k, err := tenantKey(ctx, key)
	if err != nil {
		return err
	}
	return t.s.Set(ctx, k, val, ttl)
}

func (t tenantStore) Delete(ctx context.Context, key string) error {
	k, err := tenantKey(ctx, key)
	if err != nil {
		return err
	}
	return t.s.Delete(ctx, k)
}
