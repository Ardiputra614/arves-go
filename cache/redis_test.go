package cache

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
)

func TestRedisStore(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	var s Store = Redis{Client: redis.New(redis.Options{Addr: addr}), Prefix: "arves-test:"}
	ctx := context.Background()
	calls := 0
	for range 2 {
		v, err := Remember(ctx, s, "n", time.Minute, func() (int, error) { calls++; return 42, nil })
		if err != nil || v != 42 {
			t.Fatal(v, err)
		}
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
	_ = Forget(ctx, s, "n")
	if _, ok, _ := s.Get(ctx, "n"); ok {
		t.Fatal("still there")
	}
}
