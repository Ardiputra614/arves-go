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

// Memory is an in-process store. Values vanish on restart. It holds at most
// MaxItems keys and MaxBytes of values (defaults 100,000 and 64 MB); when
// full, expired items go first, then the items closest to expiring.
type Memory struct {
	MaxItems int
	MaxBytes int64

	mu    sync.Mutex
	items map[string]item
	bytes int64
	swept time.Time
}

type item struct {
	val []byte
	exp time.Time
}

// NewMemory makes a memory store. Expired items are dropped as the store is
// used, so it starts no goroutine and can be thrown away like any value.
func NewMemory() *Memory {
	return &Memory{items: map[string]item{}}
}

func (m *Memory) limits() (int, int64) {
	n, b := m.MaxItems, m.MaxBytes
	if n <= 0 {
		n = 100_000
	}
	if b <= 0 {
		b = 64 << 20
	}
	return n, b
}

// Get returns a copy of the value, so changing it does not change the cache.
func (m *Memory) Get(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[key]
	if !ok {
		return nil, false, nil
	}
	if !it.exp.IsZero() && time.Now().After(it.exp) {
		m.remove(key)
		return nil, false, nil
	}
	return append([]byte(nil), it.val...), true, nil
}

// Set stores a copy of val. A value larger than MaxBytes is not stored.
func (m *Memory) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = map[string]item{}
	}
	maxItems, maxBytes := m.limits()
	now := time.Now()
	m.remove(key)
	if int64(len(val)) > maxBytes {
		return nil
	}
	if now.Sub(m.swept) >= time.Minute {
		m.sweep(now)
	}
	for len(m.items) >= maxItems || m.bytes+int64(len(val)) > maxBytes {
		if !m.evictOne(now) {
			break
		}
	}
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	m.items[key] = item{val: append([]byte(nil), val...), exp: exp}
	m.bytes += int64(len(val))
	return nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	m.remove(key)
	m.mu.Unlock()
	return nil
}

// Len reports how many items the store holds, expired ones included until
// they are swept.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.items)
}

func (m *Memory) remove(key string) {
	if it, ok := m.items[key]; ok {
		m.bytes -= int64(len(it.val))
		delete(m.items, key)
	}
}

func (m *Memory) sweep(now time.Time) {
	m.swept = now
	for k, it := range m.items {
		if !it.exp.IsZero() && now.After(it.exp) {
			m.remove(k)
		}
	}
}

// evictOne drops an expired item, or else the one of a small sample that
// expires first (items without expiry count as last). It reports whether
// anything was dropped.
func (m *Memory) evictOne(now time.Time) bool {
	victim, seen := "", 0
	var victimExp time.Time
	for k, it := range m.items { // map order is random: a cheap sample
		if !it.exp.IsZero() && now.After(it.exp) {
			m.remove(k)
			return true
		}
		if victim == "" || (!it.exp.IsZero() && (victimExp.IsZero() || it.exp.Before(victimExp))) {
			victim, victimExp = k, it.exp
		}
		if seen++; seen >= 16 {
			break
		}
	}
	if victim == "" {
		return false
	}
	m.remove(victim)
	return true
}

// Remember returns the cached value for key, or runs fn, caches its result
// for ttl and returns it. Errors from fn are not cached.
func Remember[T any](ctx context.Context, s Store, key string, ttl time.Duration, fn func() (T, error)) (T, error) {
	var v T
	if g, ok := s.(*Group); ok { // read and write under the same version
		p, err := g.at(ctx)
		if err != nil {
			return fn()
		}
		s = p
	}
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
