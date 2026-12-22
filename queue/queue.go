// Package queue runs slow work (emails, reports, image resizing) outside the
// request, with retries.
//
//	queue.Register("send-welcome", func(ctx context.Context, p []byte) error {
//	    var in struct{ UserID int64 }
//	    json.Unmarshal(p, &in)
//	    return sendWelcome(ctx, in.UserID)
//	})
//	app.Queue.Push(ctx, "send-welcome", map[string]any{"UserID": u.ID}, 0)
//
// Drivers: Memory (in the app process, lost on restart) and Database
// (jobs table, survives restarts, run workers with `arves queue:work`).
package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/tenant"
)

// Handler does one job. Return an error to retry it later.
type Handler func(ctx context.Context, payload []byte) error

var (
	mu       sync.RWMutex
	handlers = map[string]Handler{}
)

// Register adds a job handler by name.
func Register(name string, h Handler) {
	mu.Lock()
	handlers[name] = h
	mu.Unlock()
}

func handler(name string) (Handler, bool) {
	mu.RLock()
	defer mu.RUnlock()
	h, ok := handlers[name]
	return h, ok
}

// Queue accepts jobs.
type Queue interface {
	Push(ctx context.Context, name string, payload any, delay time.Duration) error
}

// Options for workers.
type Options struct {
	Workers  int           // default 2
	MaxTries int           // default 3; then the job goes to failed_jobs
	Backoff  time.Duration // wait before a retry, doubled each time (at most 1 hour); default 10s
	// Timeout is the longest one job may run; its context is cancelled then.
	// Default 5 minutes. A job still marked as running after Timeout plus one
	// minute is taken to be from a worker that died, and runs again.
	Timeout time.Duration
	// Grace is how long running jobs may keep going after the worker is told
	// to stop (Ctrl+C, deploy) before their context is cancelled. Default 25s,
	// within the usual 30 to 90 seconds a service manager waits.
	Grace  time.Duration
	Logger *slog.Logger
}

func (o *Options) defaults() {
	if o.Workers <= 0 {
		o.Workers = 2
	}
	if o.MaxTries <= 0 {
		o.MaxTries = 3
	}
	if o.Backoff <= 0 {
		o.Backoff = 10 * time.Second
	}
	if o.Timeout <= 0 {
		o.Timeout = 5 * time.Minute
	}
	if o.Grace <= 0 {
		o.Grace = 25 * time.Second
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
}

// backoff is the wait before try number tries+1, doubled each time and
// capped at an hour so a large MaxTries cannot overflow.
func (o Options) backoff(tries int) time.Duration {
	d := o.Backoff
	for i := 1; i < tries && d < time.Hour; i++ {
		d *= 2
	}
	return min(d, time.Hour)
}

// jobContext gives a job its own deadline. When the worker is told to stop,
// the job may finish for up to Grace before it is cancelled too.
func (o Options) jobContext(worker context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(worker), o.Timeout)
	var mu sync.Mutex
	var t *time.Timer
	stop := context.AfterFunc(worker, func() {
		mu.Lock()
		t = time.AfterFunc(o.Grace, cancel)
		mu.Unlock()
	})
	return ctx, func() {
		stop()
		mu.Lock()
		if t != nil {
			t.Stop()
		}
		mu.Unlock()
		cancel()
	}
}

// envelope carries the tenant of the request that pushed a job, so the job
// runs for the same tenant. Every job is wrapped, also jobs without a tenant
// (Tenant is then empty): a payload built from user input, such as a map
// with an "_arves_tenant" key, therefore always stays inside _arves_payload
// and can never choose the tenant its job runs for. Jobs queued by older
// versions as a plain payload still run, without a tenant.
type envelope struct {
	Tenant  string          `json:"_arves_tenant"`
	Payload json.RawMessage `json:"_arves_payload"`
}

func encode(ctx context.Context, payload any) ([]byte, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	id, _ := tenant.ID(ctx)
	return json.Marshal(envelope{Tenant: id, Payload: b})
}

func decode(ctx context.Context, b []byte) (context.Context, []byte) {
	if !bytes.HasPrefix(b, []byte(`{"_arves_tenant":`)) {
		return ctx, b
	}
	var e envelope
	if json.Unmarshal(b, &e) != nil || e.Payload == nil {
		return ctx, b
	}
	if e.Tenant != "" && tenant.Valid(e.Tenant) {
		ctx = tenant.With(ctx, e.Tenant)
	}
	return ctx, e.Payload
}

func run(ctx context.Context, name string, payload []byte) (err error) {
	h, ok := handler(name)
	if !ok {
		return fmt.Errorf("queue: no handler registered for %q", name)
	}
	ctx, payload = decode(ctx, payload)
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("queue: job %q panicked: %v", name, p)
		}
	}()
	return h(ctx, payload)
}

// ---- memory driver ----

type memJob struct {
	name    string
	payload []byte
	tries   int
}

// Memory runs jobs in goroutines of this process.
type Memory struct {
	jobs chan memJob
	opt  Options
	wg   sync.WaitGroup
	ctx  context.Context
}

// NewMemory starts workers that stop when ctx ends.
func NewMemory(ctx context.Context, opt Options) *Memory {
	opt.defaults()
	m := &Memory{jobs: make(chan memJob, 1000), opt: opt, ctx: ctx}
	for i := 0; i < opt.Workers; i++ {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case j := <-m.jobs:
					jctx, done := opt.jobContext(ctx)
					err := run(jctx, j.name, j.payload)
					done()
					if err != nil {
						j.tries++
						if j.tries < opt.MaxTries {
							opt.Logger.Warn("job failed", "job", j.name, "try", j.tries, "error", err)
							time.AfterFunc(opt.backoff(j.tries), func() { m.send(j) })
						} else {
							opt.Logger.Error("job failed for good; the memory queue keeps no failed list", "job", j.name, "tries", j.tries, "error", err)
						}
					}
				}
			}
		}()
	}
	return m
}

func (m *Memory) Push(ctx context.Context, name string, payload any, delay time.Duration) error {
	b, err := encode(ctx, payload)
	if err != nil {
		return err
	}
	j := memJob{name: name, payload: b}
	if delay > 0 {
		time.AfterFunc(delay, func() { m.send(j) })
		return nil
	}
	select {
	case m.jobs <- j:
		return nil
	case <-m.ctx.Done():
		return errors.New("queue: the memory queue has stopped")
	case <-ctx.Done():
		// the queue is full and the caller (say, a request) gave up waiting
		return fmt.Errorf("queue: the memory queue is full: %w", ctx.Err())
	}
}

// send hands a job to the workers, giving up once they have stopped instead
// of blocking forever.
func (m *Memory) send(j memJob) bool {
	select {
	case m.jobs <- j:
		return true
	case <-m.ctx.Done():
		m.opt.Logger.Warn("job dropped: the memory queue has stopped", "job", j.name)
		return false
	}
}

// ---- database driver ----

// Job is a row of the jobs table.
type Job struct {
	ID          int64      `db:"id"`
	Name        string     `db:"name"`
	Payload     string     `db:"payload"`
	Attempts    int        `db:"attempts"`
	AvailableAt time.Time  `db:"available_at"`
	ReservedAt  *time.Time `db:"reserved_at"`
	CreatedAt   time.Time  `db:"created_at"`
}

// TableName is "jobs".
func (Job) TableName() string { return "jobs" }

// FailedJob is a job that ran out of tries.
type FailedJob struct {
	ID       int64     `db:"id"`
	Name     string    `db:"name"`
	Payload  string    `db:"payload"`
	Error    string    `db:"error"`
	FailedAt time.Time `db:"failed_at"`
}

// TableName is "failed_jobs".
func (FailedJob) TableName() string { return "failed_jobs" }

// RegisterMigrations adds the jobs and failed_jobs tables to your migrations.
// It is safe to call more than once.
func RegisterMigrations() { registerOnce.Do(registerMigrations) }

var registerOnce sync.Once

func registerMigrations() {
	migrate.Register("0000_00_00_000010_create_jobs_tables",
		func(s *migrate.Schema) error {
			if err := s.Create("jobs", func(t *migrate.Table) {
				t.ID()
				t.String("name", 120)
				t.Text("payload")
				t.Integer("attempts").Default(0)
				t.DateTime("available_at").Index()
				t.DateTime("reserved_at").Nullable()
				t.DateTime("created_at")
			}); err != nil {
				return err
			}
			return s.Create("failed_jobs", func(t *migrate.Table) {
				t.ID()
				t.String("name", 120)
				t.Text("payload")
				t.Text("error")
				t.DateTime("failed_at")
			})
		},
		func(s *migrate.Schema) error {
			if err := s.Drop("failed_jobs"); err != nil {
				return err
			}
			return s.Drop("jobs")
		})
}

// Check is a readiness check: it fails when the memory queue is more than
// nine tenths full, which means workers do not keep up.
func (m *Memory) Check(context.Context) error {
	if n, c := len(m.jobs), cap(m.jobs); n*10 > c*9 {
		return fmt.Errorf("queue: %d of %d places used", n, c)
	}
	return nil
}

// Check returns a readiness check that fails when jobs wait more than late
// past their time (default 10 minutes), which means no worker runs or the
// workers do not keep up, or when the jobs table cannot be read.
func (q *Database) Check(late time.Duration) func(ctx context.Context) error {
	if late <= 0 {
		late = 10 * time.Minute
	}
	return func(ctx context.Context) error {
		n, err := database.For[Job](q.DB).Where("reserved_at", nil).Where("available_at", "<", time.Now().UTC().Add(-late)).Count(ctx)
		if err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("queue: %d jobs wait longer than %s", n, late)
		}
		return nil
	}
}

// Database stores jobs in the jobs table.
type Database struct {
	DB  *database.DB
	opt Options
}

// NewDatabase makes a database queue. Call Work to process jobs.
func NewDatabase(db *database.DB, opt Options) *Database {
	opt.defaults()
	return &Database{DB: db, opt: opt}
}

func (q *Database) Push(ctx context.Context, name string, payload any, delay time.Duration) error {
	b, err := encode(ctx, payload)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	j := Job{Name: name, Payload: string(b), AvailableAt: now.Add(delay), CreatedAt: now}
	return database.For[Job](q.DB).Create(ctx, &j)
}

// Work processes jobs until ctx ends. Several workers, even on several
// servers, can share one table: a job is claimed with an atomic update.
func (q *Database) Work(ctx context.Context) error {
	var wg sync.WaitGroup
	for i := 0; i < q.opt.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				did, err := q.RunNext(ctx)
				if err != nil && ctx.Err() == nil {
					q.opt.Logger.Error("queue worker", "error", err)
				}
				if !did {
					select {
					case <-ctx.Done():
					case <-time.After(time.Second):
					}
				}
			}
		}()
	}
	wg.Wait()
	return nil
}

// RunNext claims and runs one available job. It reports whether one ran.
func (q *Database) RunNext(ctx context.Context) (bool, error) {
	now := time.Now().UTC()
	stale := now.Add(-max(15*time.Minute, q.opt.Timeout+time.Minute)) // a worker that died while running
	jobs := database.For[Job](q.DB)
	cand, err := jobs.Where("available_at", "<=", now).
		WhereRaw("reserved_at IS NULL OR reserved_at < ?", stale).
		OrderBy("id").Limit(1).Get(ctx)
	if err != nil || len(cand) == 0 {
		return false, err
	}
	j := cand[0]
	claimed, err := jobs.Where("id", j.ID).Where("attempts", j.Attempts).
		Update(ctx, map[string]any{"reserved_at": now, "attempts": j.Attempts + 1})
	if err != nil || claimed == 0 {
		return false, err // another worker took it
	}
	jctx, done := q.opt.jobContext(ctx)
	runErr := run(jctx, j.Name, []byte(j.Payload))
	done()
	ctx = context.WithoutCancel(ctx) // record the result even while stopping
	if runErr == nil {
		_, err = jobs.Where("id", j.ID).ForceDelete(ctx)
		return true, err
	}
	tries := j.Attempts + 1
	q.opt.Logger.Warn("job failed", "job", j.Name, "try", tries, "error", runErr)
	if tries >= q.opt.MaxTries {
		err = q.DB.Transaction(ctx, func(tx *database.DB) error {
			f := FailedJob{Name: j.Name, Payload: j.Payload, Error: runErr.Error(), FailedAt: now}
			if err := database.For[FailedJob](tx).Create(ctx, &f); err != nil {
				return err
			}
			_, err := database.For[Job](tx).Where("id", j.ID).ForceDelete(ctx)
			return err
		})
		return true, err
	}
	_, err = jobs.Where("id", j.ID).Update(ctx, map[string]any{
		"reserved_at": nil, "available_at": now.Add(q.opt.backoff(tries)),
	})
	return true, err
}

// Failed lists the newest failed jobs, up to 100.
func (q *Database) Failed(ctx context.Context) ([]FailedJob, error) {
	return database.For[FailedJob](q.DB).OrderBy("id", "desc").Limit(100).Get(ctx)
}

// Retry puts failed jobs back on the queue. With no ids it retries them all.
// It returns how many went back.
func (q *Database) Retry(ctx context.Context, ids ...int64) (int, error) {
	n := 0
	err := q.DB.Transaction(ctx, func(tx *database.DB) error {
		f := database.For[FailedJob](tx)
		if len(ids) > 0 {
			in := make([]any, len(ids))
			for i, id := range ids {
				in[i] = id
			}
			f = f.WhereIn("id", in...)
		}
		rows, err := f.Get(ctx)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		for _, r := range rows {
			j := Job{Name: r.Name, Payload: r.Payload, AvailableAt: now, CreatedAt: now}
			if err := database.For[Job](tx).Create(ctx, &j); err != nil {
				return err
			}
			if _, err := database.For[FailedJob](tx).Where("id", r.ID).ForceDelete(ctx); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}
