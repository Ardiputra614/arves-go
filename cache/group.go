package cache

import (
	"context"
	"crypto/rand"
	"time"
)

// Group is a Store whose keys can all be dropped at once, for data that
// changes together, such as everything read from the product tables:
//
//	products := cache.NewGroup(store, "products")
//	list, err := cache.Remember(ctx, products, "home", time.Minute, load)
//	...
//	products.Flush(ctx) // after an admin saved a product
//
// It works on every store; on Redis the flush reaches all servers. A value
// that Remember was still loading during a flush is not used afterwards.
// Old values stay in the store, unused, until their time is over, so always
// give them one.
type Group struct {
	store Store
	name  string
}

// NewGroup makes a group in store. Two groups with one name are the same.
func NewGroup(store Store, name string) *Group { return &Group{store: store, name: name} }

func (g *Group) version() string { return "group:" + g.name }

// at returns the group as it is now: a flush later does not move it.
func (g *Group) at(ctx context.Context) (pinned, error) {
	v, ok, err := g.store.Get(ctx, g.version())
	if err != nil {
		return pinned{}, err
	}
	if !ok {
		v = []byte(rand.Text())
		if err := g.store.Set(ctx, g.version(), v, 0); err != nil {
			return pinned{}, err
		}
	}
	return pinned{store: g.store, prefix: g.version() + ":" + string(v) + ":"}, nil
}

// Flush drops every key of the group.
func (g *Group) Flush(ctx context.Context) error {
	return g.store.Set(ctx, g.version(), []byte(rand.Text()), 0)
}

// Get returns the value and whether it was there.
func (g *Group) Get(ctx context.Context, key string) ([]byte, bool, error) {
	p, err := g.at(ctx)
	if err != nil {
		return nil, false, err
	}
	return p.Get(ctx, key)
}

// Set stores the value for ttl.
func (g *Group) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	p, err := g.at(ctx)
	if err != nil {
		return err
	}
	return p.Set(ctx, key, val, ttl)
}

// Delete removes one key.
func (g *Group) Delete(ctx context.Context, key string) error {
	p, err := g.at(ctx)
	if err != nil {
		return err
	}
	return p.Delete(ctx, key)
}

type pinned struct {
	store  Store
	prefix string
}

func (p pinned) Get(ctx context.Context, key string) ([]byte, bool, error) {
	return p.store.Get(ctx, p.prefix+key)
}

func (p pinned) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	return p.store.Set(ctx, p.prefix+key, val, ttl)
}

func (p pinned) Delete(ctx context.Context, key string) error {
	return p.store.Delete(ctx, p.prefix+key)
}
