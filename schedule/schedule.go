// Package schedule runs tasks at set times, like cron, from inside the app.
//
//	s := schedule.New(app.Config.Location(), app.Logger)
//	s.Call("laporan harian", sendDailyReport).DailyAt("07:00")
//	s.Call("bersihkan sesi", cleanup).Hourly()
//	s.Call("backup", runBackup).Cron("30 2 * * *")
//	go s.Run(ctx)   // or the command: arves schedule:work
package schedule

import (
	"context"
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
	Name    string
	fn      func(ctx context.Context) error
	spec    *cronSpec
	running atomic.Bool
	overlap bool
}

// Scheduler holds tasks and runs them on time.
type Scheduler struct {
	loc   *time.Location
	log   *slog.Logger
	mu    sync.Mutex
	tasks []*Task
}

// New makes a scheduler that reads times in loc (APP_TIMEZONE).
func New(loc *time.Location, log *slog.Logger) *Scheduler {
	if loc == nil {
		loc = time.UTC
	}
	if log == nil {
		log = slog.Default()
	}
	return &Scheduler{loc: loc, log: log}
}

// Call adds a task. Set its timing with one of the methods on Task.
func (s *Scheduler) Call(name string, fn func(ctx context.Context) error) *Task {
	t := &Task{Name: name, fn: fn, spec: mustCron("* * * * *")}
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
	return t
}

// AllowOverlap lets a new run start while the last one is still running.
// By default a run is skipped when the previous one has not finished.
func (t *Task) AllowOverlap() *Task { t.overlap = true; return t }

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

// Run checks the tasks at the start of every minute until ctx ends.
func (s *Scheduler) Run(ctx context.Context) error {
	for {
		next := time.Now().Truncate(time.Minute).Add(time.Minute)
		select {
		case <-ctx.Done():
			return nil
		case now := <-time.After(time.Until(next)):
			for _, t := range s.Due(now) {
				s.start(ctx, t)
			}
		}
	}
}

func (s *Scheduler) start(ctx context.Context, t *Task) {
	if !t.overlap && !t.running.CompareAndSwap(false, true) {
		s.log.Warn("task skipped, previous run still going", "task", t.Name)
		return
	}
	go func() {
		defer t.running.Store(false)
		defer func() {
			if p := recover(); p != nil {
				s.log.Error("task panicked", "task", t.Name, "panic", p)
			}
		}()
		start := time.Now()
		if err := t.fn(ctx); err != nil {
			s.log.Error("task failed", "task", t.Name, "error", err)
			return
		}
		s.log.Info("task done", "task", t.Name, "ms", time.Since(start).Milliseconds())
	}()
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
