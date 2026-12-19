// Package cache keeps values for a while so slow work runs less often.
//
//	stats, err := cache.Remember(ctx, c, "home:stats", 5*time.Minute, func() (Stats, error) {
//	    return loadStats(ctx)
//	})
//
// The memory store is built in. Other stores (Redis) implement Store.
package cache

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// Store saves bytes by key.
type Store interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
}

// Memory is an in-process store. Values vanish on restart.
type Memory struct {
	mu    sync.Mutex
	items map[string]item
}

type item struct {
	val []byte
	exp time.Time
}

// NewMemory makes a memory store that drops expired items every minute.
func NewMemory() *Memory {
	m := &Memory{items: map[string]item{}}
	go func() {
		for range time.Tick(time.Minute) {
			m.mu.Lock()
			now := time.Now()
			for k, it := range m.items {
				if !it.exp.IsZero() && now.After(it.exp) {
					delete(m.items, k)
				}
			}
			m.mu.Unlock()
		}
	}()
	return m
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[key]
	if !ok || (!it.exp.IsZero() && time.Now().After(it.exp)) {
		return nil, false, nil
	}
	return it.val, true, nil
}

func (m *Memory) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var exp time.Time
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}
	m.items[key] = item{val: val, exp: exp}
	return nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	delete(m.items, key)
	m.mu.Unlock()
	return nil
}

// Remember returns the cached value for key, or runs fn, caches its result
// for ttl and returns it. Errors from fn are not cached.
func Remember[T any](ctx context.Context, s Store, key string, ttl time.Duration, fn func() (T, error)) (T, error) {
	var v T
	if b, ok, err := s.Get(ctx, key); err == nil && ok && json.Unmarshal(b, &v) == nil {
		return v, nil
	}
	v, err := fn()
	if err != nil {
		return v, err
	}
	if b, err := json.Marshal(v); err == nil {
		_ = s.Set(ctx, key, b, ttl)
	}
	return v, nil
}

// Forget removes a key.
func Forget(ctx context.Context, s Store, key string) error { return s.Delete(ctx, key) }
