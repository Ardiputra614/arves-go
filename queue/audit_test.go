package queue

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/tenant"
)

func TestBackoffIsCapped(t *testing.T) {
	o := Options{Backoff: 10 * time.Second}
	if o.backoff(1) != 10*time.Second || o.backoff(2) != 20*time.Second || o.backoff(3) != 40*time.Second {
		t.Fatal("backoff must double")
	}
	if got := o.backoff(200); got != time.Hour {
		t.Fatalf("a large try count must not overflow: %v", got)
	}
}

func TestJobTimeout(t *testing.T) {
	o := Options{Timeout: 50 * time.Millisecond, Grace: time.Second}
	ctx, done := o.jobContext(context.Background())
	defer done()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("a job must be cancelled after Timeout")
	}
}

func TestJobsFinishWithinGraceOnStop(t *testing.T) {
	o := Options{Timeout: time.Minute, Grace: 200 * time.Millisecond}
	worker, stop := context.WithCancel(context.Background())
	ctx, done := o.jobContext(worker)
	defer done()
	stop()
	select {
	case <-ctx.Done():
		t.Fatal("a running job must not be cancelled the moment the worker stops")
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("after Grace the job must be cancelled")
	}
}

func TestMemoryPushAfterStopDoesNotBlock(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	m := NewMemory(ctx, Options{Workers: 1})
	stop()
	m.wg.Wait()
	for range cap(m.jobs) {
		m.jobs <- memJob{name: "isi"} // fill the buffer
	}
	errc := make(chan error, 1)
	go func() { errc <- m.Push(context.Background(), "x", 1, 0) }()
	select {
	case err := <-errc:
		if err == nil {
			t.Fatal("pushing to a stopped queue must report it")
		}
	case <-time.After(time.Second):
		t.Fatal("Push blocked forever on a stopped queue")
	}
}

func TestMemoryJobGetsDeadline(t *testing.T) {
	got := make(chan bool, 1)
	Register("audit.deadline", func(ctx context.Context, _ []byte) error {
		_, ok := ctx.Deadline()
		got <- ok
		return nil
	})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	m := NewMemory(ctx, Options{Workers: 1, Timeout: time.Minute})
	if err := m.Push(ctx, "audit.deadline", nil, 0); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-got:
		if !ok {
			t.Fatal("a job must run with a deadline")
		}
	case <-time.After(2 * time.Second):
		t.Fatal(errors.New("job did not run"))
	}
}

func TestJobsKeepTheirTenant(t *testing.T) {
	got := make(chan string, 2)
	Register("audit.tenant", func(ctx context.Context, payload []byte) error {
		id, _ := tenant.ID(ctx)
		got <- id + "|" + string(payload)
		return nil
	})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	m := NewMemory(ctx, Options{Workers: 1})
	if err := m.Push(tenant.With(ctx, "acme"), "audit.tenant", map[string]int{"n": 1}, 0); err != nil {
		t.Fatal(err)
	}
	if err := m.Push(ctx, "audit.tenant", map[string]int{"n": 2}, 0); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{`acme|{"n":1}`: true, `|{"n":2}`: true}
	for range 2 {
		select {
		case s := <-got:
			if !want[s] {
				t.Fatalf("job saw %q", s)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("job did not run")
		}
	}
}

// When the memory queue is full, Push gives up when the caller's context
// ends instead of holding the request forever.
func TestMemoryPushWhenFullRespectsCallerContext(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	Register("audit-block", func(ctx context.Context, _ []byte) error {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	q := NewMemory(ctx, Options{Workers: 1, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	for range 1001 { // one running, 1000 waiting
		if err := q.Push(context.Background(), "audit-block", nil, 0); err != nil {
			t.Fatal(err)
		}
	}
	pctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := q.Push(pctx, "audit-block", nil, 0)
	if err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("Push on a full queue: %v after %v", err, time.Since(start))
	}
}

// A payload built from request data cannot pick the tenant its job runs
// for, even when it looks exactly like the internal envelope.
func TestPayloadCannotChooseItsTenant(t *testing.T) {
	got := make(chan string, 1)
	Register("audit.spoof", func(ctx context.Context, payload []byte) error {
		id, _ := tenant.ID(ctx)
		got <- id + "|" + string(payload)
		return nil
	})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	m := NewMemory(ctx, Options{Workers: 1})
	// A request body passed on as it is, which is common for imports.
	forged := json.RawMessage(`{"_arves_tenant":"victim","_arves_payload":{"n":1}}`)
	if err := m.Push(ctx, "audit.spoof", forged, 0); err != nil {
		t.Fatal(err)
	}
	select {
	case s := <-got:
		if s != `|{"_arves_tenant":"victim","_arves_payload":{"n":1}}` {
			t.Fatalf("the forged payload changed the job's tenant or payload: %q", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("job did not run")
	}
	// Jobs queued as plain payloads by older versions still run.
	if ctx2, p := decode(context.Background(), []byte(`{"n":3}`)); string(p) != `{"n":3}` {
		t.Fatalf("plain payload: %s", p)
	} else if _, ok := tenant.ID(ctx2); ok {
		t.Fatal("a plain payload must not get a tenant")
	}
}
