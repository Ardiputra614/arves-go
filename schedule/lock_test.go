package schedule

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestMemoryLock(t *testing.T) {
	var m MemoryLock
	ctx := context.Background()
	rel, ok, _ := m.Acquire(ctx, "a", time.Hour)
	if !ok {
		t.Fatal("first acquire")
	}
	if _, ok, _ := m.Acquire(ctx, "a", time.Hour); ok {
		t.Fatal("held lock taken twice")
	}
	rel()
	if _, ok, _ := m.Acquire(ctx, "a", 10*time.Millisecond); !ok {
		t.Fatal("released lock not free")
	}
	time.Sleep(20 * time.Millisecond)
	if _, ok, _ := m.Acquire(ctx, "a", time.Hour); !ok {
		t.Fatal("expired lock not free")
	}
}

// A task still running is not started again on the next minute, and when
// the scheduler stops, running tasks see ctx end and are waited for.
func TestTickSkipsRunningTaskAndStopsCleanly(t *testing.T) {
	s := New(time.UTC, quiet)
	var started, ended atomic.Int32
	s.Call("lambat", func(ctx context.Context) error {
		started.Add(1)
		<-ctx.Done()
		ended.Add(1)
		return nil
	}).EveryMinute()
	ctx, cancel := context.WithCancel(context.Background())
	m := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	s.tick(ctx, m)
	for started.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	s.tick(ctx, m.Add(time.Minute))
	time.Sleep(20 * time.Millisecond)
	if n := started.Load(); n != 1 {
		t.Fatalf("running task started again: %d", n)
	}
	cancel()
	s.wg.Wait()
	if ended.Load() != 1 {
		t.Fatal("task did not see the stop")
	}
}

func TestPanickingTaskIsAnError(t *testing.T) {
	s := New(time.UTC, quiet)
	s.Call("rusak", func(context.Context) error { panic("boom") }).EveryMinute()
	errs := s.RunDue(context.Background())
	if len(errs) != 1 {
		t.Fatalf("got %v", errs)
	}
	// the lock was released even though the task panicked
	if errs := s.RunDue(context.Background()); len(errs) != 1 {
		t.Fatalf("second run: %v", errs)
	}
}

func TestRedisLock(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	c := redis.New(redis.Options{Addr: addr})
	defer c.Close()
	l := RedisLock{Client: c}
	ctx := context.Background()
	name := "test-" + time.Now().Format("150405.000000000")
	rel, ok, err := l.Acquire(ctx, name, time.Minute)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, ok, err := l.Acquire(ctx, name, time.Minute); err != nil || ok {
		t.Fatalf("held lock taken twice: %v %v", ok, err)
	}
	rel()
	if _, ok, _ := l.Acquire(ctx, name, 50*time.Millisecond); !ok {
		t.Fatal("released lock not free")
	}
	time.Sleep(100 * time.Millisecond)
	rel2, ok, _ := l.Acquire(ctx, name, time.Minute)
	if !ok {
		t.Fatal("expired lock not free")
	}
	rel() // stale release must not remove the new owner's lock
	if _, ok, _ := l.Acquire(ctx, name, time.Minute); ok {
		t.Fatal("stale release removed the lock")
	}
	rel2()
}
