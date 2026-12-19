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
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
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
	Backoff  time.Duration // wait before a retry, doubled each time; default 10s
	Logger   *slog.Logger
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
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
}

func run(ctx context.Context, name string, payload []byte) (err error) {
	h, ok := handler(name)
	if !ok {
		return fmt.Errorf("queue: no handler registered for %q", name)
	}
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
}

// NewMemory starts workers that stop when ctx ends.
func NewMemory(ctx context.Context, opt Options) *Memory {
	opt.defaults()
	m := &Memory{jobs: make(chan memJob, 1000), opt: opt}
	for i := 0; i < opt.Workers; i++ {
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case j := <-m.jobs:
					if err := run(ctx, j.name, j.payload); err != nil {
						j.tries++
						opt.Logger.Warn("job failed", "job", j.name, "try", j.tries, "error", err)
						if j.tries < opt.MaxTries {
							go func(j memJob) {
								time.Sleep(opt.Backoff << (j.tries - 1))
								m.jobs <- j
							}(j)
						}
					}
				}
			}
		}()
	}
	return m
}

func (m *Memory) Push(_ context.Context, name string, payload any, delay time.Duration) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	j := memJob{name: name, payload: b}
	if delay > 0 {
		time.AfterFunc(delay, func() { m.jobs <- j })
		return nil
	}
	m.jobs <- j
	return nil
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
func RegisterMigrations() {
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
	b, err := json.Marshal(payload)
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
				if err != nil {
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
	stale := now.Add(-15 * time.Minute) // a worker that died while running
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
	runErr := run(ctx, j.Name, []byte(j.Payload))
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
		"reserved_at": nil, "available_at": now.Add(q.opt.Backoff << (tries - 1)),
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
