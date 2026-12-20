package cache

import (
	"context"
	"fmt"
	"runtime"
	"testing"
	"time"
)

func TestMemoryStartsNoGoroutines(t *testing.T) {
	before := runtime.NumGoroutine()
	for range 200 {
		NewMemory()
	}
	time.Sleep(10 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Fatalf("goroutines grew from %d to %d", before, after)
	}
}

func TestMemoryIsBounded(t *testing.T) {
	ctx := context.Background()
	m := &Memory{MaxItems: 100, MaxBytes: 1 << 20}
	for i := range 1000 {
		m.Set(ctx, fmt.Sprint("k", i), []byte("v"), time.Hour)
	}
	if n := m.Len(); n > 100 {
		t.Fatalf("holds %d items, limit 100", n)
	}
	m = &Memory{MaxBytes: 1000}
	for i := range 100 {
		m.Set(ctx, fmt.Sprint("k", i), make([]byte, 100), time.Hour)
	}
	if m.bytes > 1000 {
		t.Fatalf("holds %d bytes, limit 1000", m.bytes)
	}
	m.Set(ctx, "huge", make([]byte, 2000), time.Hour)
	if _, ok, _ := m.Get(ctx, "huge"); ok {
		t.Fatal("value bigger than the whole cache was stored")
	}
	// the key that is about to expire goes first
	m = &Memory{MaxItems: 2}
	m.Set(ctx, "short", []byte("a"), time.Minute)
	m.Set(ctx, "long", []byte("b"), time.Hour)
	m.Set(ctx, "new", []byte("c"), time.Hour)
	if _, ok, _ := m.Get(ctx, "short"); ok {
		t.Error("evicted the wrong item")
	}
	if _, ok, _ := m.Get(ctx, "long"); !ok {
		t.Error("kept item missing")
	}
}

func TestMemoryValuesAreCopies(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	v := []byte("asli")
	m.Set(ctx, "k", v, 0)
	v[0] = 'X'
	got, _, _ := m.Get(ctx, "k")
	if string(got) != "asli" {
		t.Fatalf("changing the value after Set changed the cache: %q", got)
	}
	got[0] = 'Y'
	again, _, _ := m.Get(ctx, "k")
	if string(again) != "asli" {
		t.Fatalf("changing a Get result changed the cache: %q", again)
	}
}

func TestMemoryExpiredItemsAreDropped(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	m.Set(ctx, "k", []byte("v"), time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	if _, ok, _ := m.Get(ctx, "k"); ok || m.Len() != 0 {
		t.Fatal("expired item still there")
	}
}
