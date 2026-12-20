// Package schedule runs tasks at set times, like cron, from inside the app.
//
//	s := schedule.New(app.Config.Location(), app.Logger)
//	s.Call("laporan harian", sendDailyReport).DailyAt("07:00")
//	s.Call("bersihkan sesi", cleanup).Hourly()
//	s.Call("backup", runBackup).Cron("30 2 * * *")
//	go s.Run(ctx)   // or the command: arves schedule:work
//
// On several servers, share a lock so each run happens once:
//
//	s.UseLock(schedule.DatabaseLock{DB: app.DB}) // or schedule.RedisLock
//	s.Call("tagihan", kirimTagihan).DailyAt("08:00").OnOneServer()
package schedule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Task is one scheduled job.
type Task struct {
	Name      string
	fn        func(ctx context.Context) error
	spec      *cronSpec
	expr      string
	overlap   bool
	oneServer bool
	lockFor   time.Duration
}

// Scheduler holds tasks and runs them on time.
type Scheduler struct {
	loc   *time.Location
	log   *slog.Logger
	mu    sync.Mutex
	tasks []*Task
	lock  Locker
	wg    sync.WaitGroup

	lastTick atomic.Int64 // unix seconds Run last woke up, for Check
}

// UseLock shares the scheduler's locks with other processes and servers
// (DatabaseLock or RedisLock). Without it, locks hold inside this process only.
func (s *Scheduler) UseLock(l Locker) *Scheduler {
	if l != nil {
		s.lock = l
	}
	return s
}

// New makes a scheduler that reads times in loc (APP_TIMEZONE).
func New(loc *time.Location, log *slog.Logger) *Scheduler {
	if loc == nil {
		loc = time.UTC
	}
	if log == nil {
		log = slog.Default()
	}
	return &Scheduler{loc: loc, log: log, lock: &MemoryLock{}}
}

// Call adds a task. Set its timing with one of the methods on Task.
func (s *Scheduler) Call(name string, fn func(ctx context.Context) error) *Task {
	t := &Task{Name: name, fn: fn, spec: mustCron("* * * * *"), expr: "* * * * *"}
	s.mu.Lock()
	s.tasks = append(s.tasks, t)
	s.mu.Unlock()
	return t
}

// EveryMinute runs the task every minute.
func (t *Task) EveryMinute() *Task { return t.Cron("* * * * *") }

// EveryFiveMinutes runs the task every 5 minutes.
func (t *Task) EveryFiveMinutes() *Task { return t.Cron("*/5 * * * *") }

// EveryFifteenMinutes runs the task every 15 minutes.
func (t *Task) EveryFifteenMinutes() *Task { return t.Cron("*/15 * * * *") }

// Hourly runs the task at minute 0 of every hour.
func (t *Task) Hourly() *Task { return t.Cron("0 * * * *") }

// DailyAt runs the task every day at "HH:MM".
func (t *Task) DailyAt(hm string) *Task {
	h, m := hourMin(hm)
	return t.Cron(fmt.Sprintf("%d %d * * *", m, h))
}

// WeeklyOn runs the task on a weekday at "HH:MM".
func (t *Task) WeeklyOn(day time.Weekday, hm string) *Task {
	h, m := hourMin(hm)
	return t.Cron(fmt.Sprintf("%d %d * * %d", m, h, day))
}

// MonthlyOn runs the task on a day of the month at "HH:MM".
func (t *Task) MonthlyOn(day int, hm string) *Task {
	h, m := hourMin(hm)
	return t.Cron(fmt.Sprintf("%d %d %d * *", m, h, day))
}

// Cron sets a 5-field cron expression: minute hour day month weekday.
// Supports *, */n, a-b, a-b/n and lists like 1,15.
func (t *Task) Cron(expr string) *Task {
	t.spec = mustCron(expr)
	t.expr = expr
	return t
}

// Expr is the task's cron expression.
func (t *Task) Expr() string { return t.expr }

// Next is the first minute after from when the task runs, or zero if none
// within a year.
func (t *Task) Next(from time.Time) time.Time {
	m := from.Truncate(time.Minute).Add(time.Minute)
	for i := 0; i < 366*24*60; i++ {
		if t.spec.match(m) {
			return m
		}
		m = m.Add(time.Minute)
	}
	return time.Time{}
}

// Tasks lists the tasks in the order they were added.
func (s *Scheduler) Tasks() []*Task {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*Task{}, s.tasks...)
}

// Location is the time zone the schedule reads.
func (s *Scheduler) Location() *time.Location { return s.loc }

// RunDue runs, and waits for, the tasks due this minute. Use it with a system
// cron line `* * * * * /app/toko schedule:run` instead of schedule:work. Set
// UseLock so a task still running from the last minute is not started again
// by the next cron call.
func (s *Scheduler) RunDue(ctx context.Context) []error {
	minute := time.Now().In(s.loc).Truncate(time.Minute)
	var errs []error
	for _, t := range s.Due(minute) {
		release, ok := s.claim(ctx, t, minute)
		if !ok {
			continue
		}
		err := s.call(ctx, t)
		release()
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", t.Name, err))
		}
	}
	return errs
}

// AllowOverlap lets a new run start while the last one is still running.
// By default a run is skipped when the previous one has not finished.
func (t *Task) AllowOverlap() *Task { t.overlap = true; return t }

// OnOneServer runs the task on only one server each time it is due, when
// several servers run the scheduler with a shared lock (UseLock).
func (t *Task) OnOneServer() *Task { t.oneServer = true; return t }

// LockFor is the longest the task is expected to run (default 1 hour). Its
// "still running" lock ends by itself after this, in case the server dies.
func (t *Task) LockFor(d time.Duration) *Task { t.lockFor = d; return t }

// claim takes the locks the task needs for this minute. release is never nil.
func (s *Scheduler) claim(ctx context.Context, t *Task, minute time.Time) (release func(), ok bool) {
	release = func() {}
	if t.oneServer {
		key := "schedule:" + t.Name + ":" + minute.UTC().Format("200601021504")
		// kept until it expires, so a server whose clock is a little behind
		// does not run the same minute again
		_, got, err := s.lock.Acquire(ctx, key, 10*time.Minute)
		if err != nil {
			s.log.Error("task lock failed, not running", "task", t.Name, "error", err)
			return release, false
		}
		if !got {
			return release, false // another server has this minute
		}
	}
	if !t.overlap {
		ttl := t.lockFor
		if ttl <= 0 {
			ttl = time.Hour
		}
		rel, got, err := s.lock.Acquire(ctx, "schedule:"+t.Name+":running", ttl)
		if err != nil {
			s.log.Error("task lock failed, not running", "task", t.Name, "error", err)
			return release, false
		}
		if !got {
			s.log.Warn("task skipped, previous run still going", "task", t.Name)
			return release, false
		}
		release = rel
	}
	return release, true
}

// call runs the task once, turning a panic into an error.
func (s *Scheduler) call(ctx context.Context, t *Task) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
		if err != nil {
			s.log.Error("task failed", "task", t.Name, "error", err)
		}
	}()
	start := time.Now()
	if err = t.fn(ctx); err == nil {
		s.log.Info("task done", "task", t.Name, "ms", time.Since(start).Milliseconds())
	}
	return err
}

// Due lists the tasks that should run at minute now.
func (s *Scheduler) Due(now time.Time) []*Task {
	now = now.In(s.loc)
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Task
	for _, t := range s.tasks {
		if t.spec.match(now) {
			out = append(out, t)
		}
	}
	return out
}

// Run checks the tasks at the start of every minute until ctx ends. When ctx
// ends, running tasks see it cancelled and Run waits for them to return.
func (s *Scheduler) Run(ctx context.Context) error {
	defer s.wg.Wait()
	for {
		s.lastTick.Store(time.Now().Unix())
		next := time.Now().Truncate(time.Minute).Add(time.Minute)
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
			// use the minute we waited for, not the clock: a timer that fires a
			// hair early or a clock that steps back must not repeat a minute
			s.tick(ctx, next)
		}
	}
}

// Check is a readiness check for the process that runs `schedule:work`: it
// fails when Run has not woken up within maxGap (default 3 minutes), which
// means the scheduler is stuck or not running.
func (s *Scheduler) Check(maxGap time.Duration) func(ctx context.Context) error {
	if maxGap <= 0 {
		maxGap = 3 * time.Minute
	}
	return func(context.Context) error {
		last := s.lastTick.Load()
		if last == 0 {
			return errors.New("schedule: the scheduler is not running")
		}
		if gap := time.Since(time.Unix(last, 0)); gap > maxGap {
			return fmt.Errorf("schedule: no tick for %s", gap.Round(time.Second))
		}
		return nil
	}
}

// tick starts the tasks due at minute.
func (s *Scheduler) tick(ctx context.Context, minute time.Time) {
	for _, t := range s.Due(minute) {
		release, ok := s.claim(ctx, t, minute)
		if !ok {
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer release()
			_ = s.call(ctx, t)
		}()
	}
}

// ---- cron ----

type cronSpec struct{ fields [5]map[int]bool }

var bounds = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}

func mustCron(expr string) *cronSpec {
	c, err := ParseCron(expr)
	if err != nil {
		panic(err)
	}
	return c
}

// ParseCron checks a cron expression.
func ParseCron(expr string) (*cronSpec, error) {
	parts := strings.Fields(expr)
	if len(parts) != 5 {
		return nil, fmt.Errorf("schedule: %q needs 5 fields: minute hour day month weekday", expr)
	}
	c := &cronSpec{}
	for i, p := range parts {
		set := map[int]bool{}
		for _, item := range strings.Split(p, ",") {
			step := 1
			if a, b, ok := strings.Cut(item, "/"); ok {
				n, err := strconv.Atoi(b)
				if err != nil || n < 1 {
					return nil, fmt.Errorf("schedule: bad step in %q", expr)
				}
				item, step = a, n
			}
			lo, hi := bounds[i][0], bounds[i][1]
			if item != "*" {
				a, b, isRange := strings.Cut(item, "-")
				x, err := strconv.Atoi(a)
				if err != nil {
					return nil, fmt.Errorf("schedule: bad value %q in %q", item, expr)
				}
				lo, hi = x, x
				if isRange {
					if hi, err = strconv.Atoi(b); err != nil {
						return nil, fmt.Errorf("schedule: bad range %q in %q", item, expr)
					}
				} else if step > 1 {
					hi = bounds[i][1]
				}
			}
			if lo < bounds[i][0] || hi > bounds[i][1] || lo > hi {
				return nil, fmt.Errorf("schedule: %q is out of range in %q", item, expr)
			}
			for v := lo; v <= hi; v += step {
				set[v] = true
			}
		}
		c.fields[i] = set
	}
	return c, nil
}

func (c *cronSpec) match(t time.Time) bool {
	return c.fields[0][t.Minute()] && c.fields[1][t.Hour()] && c.fields[2][t.Day()] &&
		c.fields[3][int(t.Month())] && c.fields[4][int(t.Weekday())]
}

func hourMin(hm string) (int, int) {
	h, m, _ := strings.Cut(hm, ":")
	hi, _ := strconv.Atoi(h)
	mi, _ := strconv.Atoi(m)
	return hi, mi
}
