package cache

import (
	"context"
	"testing"
	"time"
)

func TestGroupFlush(t *testing.T) {
	ctx, store := context.Background(), NewMemory()
	a, b := NewGroup(store, "a"), NewGroup(store, "b")
	n := 0
	load := func() (int, error) { n++; return n, nil }
	get := func(g *Group) int {
		v, err := Remember(ctx, g, "k", time.Minute, load)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if get(a) != 1 || get(a) != 1 || get(b) != 2 {
		t.Fatal("values are not kept per group")
	}
	if err := a.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if get(a) != 3 || get(b) != 2 {
		t.Fatal("flush must drop group a only")
	}
}

// A value read before a flush must not come back after it.
func TestGroupFlushDuringLoad(t *testing.T) {
	ctx, g := context.Background(), NewGroup(NewMemory(), "g")
	_, _ = Remember(ctx, g, "k", time.Minute, func() (string, error) {
		_ = g.Flush(ctx) // another request saves new data meanwhile
		return "old", nil
	})
	v, _ := Remember(ctx, g, "k", time.Minute, func() (string, error) { return "new", nil })
	if v != "new" {
		t.Fatal("got", v)
	}
}
