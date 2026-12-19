package database_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/schedule"
)

func init() { schedule.RegisterMigrations() }

// Two servers share one database: a task marked OnOneServer runs once per
// minute, and a slow task is not started again while it still runs.
func TestScheduleLockAcrossServers(t *testing.T) {
	db, ctx := setup(t)
	lock := schedule.DatabaseLock{DB: db}

	_, ok, err := lock.Acquire(ctx, "a", time.Minute)
	if err != nil || !ok {
		t.Fatalf("first acquire: %v %v", ok, err)
	}
	if _, ok, err := lock.Acquire(ctx, "a", time.Minute); err != nil || ok {
		t.Fatalf("second acquire must fail: %v %v", ok, err)
	}
	release, ok, err := lock.Acquire(ctx, "b", time.Millisecond)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	time.Sleep(1100 * time.Millisecond) // some servers store whole seconds
	if _, ok, err := lock.Acquire(ctx, "b", time.Minute); err != nil || !ok {
		t.Fatalf("an expired lock must be taken over: %v %v", ok, err)
	}
	release() // the old owner's release must not drop the new owner's lock
	if _, ok, _ := lock.Acquire(ctx, "b", time.Minute); ok {
		t.Fatal("a stale release removed someone else's lock")
	}

	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	var runs atomic.Int32
	servers := make([]*schedule.Scheduler, 3)
	for i := range servers {
		servers[i] = schedule.New(time.UTC, quiet).UseLock(lock)
		servers[i].Call("tagihan", func(context.Context) error { runs.Add(1); return nil }).EveryMinute().OnOneServer()
	}
	var wg sync.WaitGroup
	for _, s := range servers {
		wg.Add(1)
		go func() { defer wg.Done(); s.RunDue(ctx) }()
	}
	wg.Wait()
	if n := runs.Load(); n != 1 {
		t.Fatalf("OnOneServer task ran %d times this minute", n)
	}

	// schedule:run from cron while the last minute's run is still going
	started := make(chan struct{})
	finish := make(chan struct{})
	var slow atomic.Int32
	mk := func() *schedule.Scheduler {
		s := schedule.New(time.UTC, quiet).UseLock(lock)
		s.Call("lambat", func(context.Context) error {
			if slow.Add(1) == 1 {
				close(started)
				<-finish
			}
			return nil
		}).EveryMinute()
		return s
	}
	first, second := mk(), mk()
	done := make(chan struct{})
	go func() { first.RunDue(ctx); close(done) }()
	<-started
	second.RunDue(ctx)
	close(finish)
	<-done
	if n := slow.Load(); n != 1 {
		t.Fatalf("slow task started %d times while still running", n)
	}
	// once finished, it can run again
	mk().RunDue(ctx)
	if n := slow.Load(); n != 2 {
		t.Fatalf("lock was not released after the run: %d", n)
	}
}
