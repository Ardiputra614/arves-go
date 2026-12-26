package foundation

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Ardiputra614/arves-go/web"
)

// healthChecks holds the readiness checks of an app.
type healthChecks struct {
	mu       sync.RWMutex
	checks   map[string]func(context.Context) error
	stopping atomic.Bool
}

// HealthCheck adds a readiness check, shown by name on /readyz. The app
// adds "database" itself when DB_CONNECTION is set. Add others for what the
// app needs to serve requests:
//
//	app.HealthCheck("redis", app.Redis.Ping)
//	app.HealthCheck("queue", app.Queue.(*queue.Database).Check(10*time.Minute))
//
// Each check gets 2 seconds. Its error is logged, never shown on /readyz,
// so addresses and passwords in errors stay private.
func (a *App) HealthCheck(name string, fn func(ctx context.Context) error) {
	a.health.mu.Lock()
	defer a.health.mu.Unlock()
	a.health.checks[name] = fn
}

func (a *App) addHealthRoutes() {
	a.health = &healthChecks{checks: map[string]func(context.Context) error{}}
	name := a.Config.Name
	alive := func(c *web.Context) error {
		return c.JSON(http.StatusOK, web.Map{"status": "ok", "app": name})
	}
	// /health, /healthz and /livez say the process answers; they never touch
	// the database, so a slow database does not get the app restarted.
	// /health has no route name: an app that already has its own GET /health,
	// maybe named "health", keeps it.
	a.Router.Get("/health", alive)
	a.Router.Get("/healthz", alive).Name("healthz")
	a.Router.Get("/livez", alive).Name("livez")
	a.Router.Get("/readyz", a.ready).Name("readyz")
}

// ready runs every check at once and answers 503 when one fails or the
// server is shutting down, so a load balancer stops sending traffic.
func (a *App) ready(c *web.Context) error {
	c.Response.Header().Set("Cache-Control", "no-store")
	if a.health.stopping.Load() {
		return c.JSON(http.StatusServiceUnavailable, web.Map{"status": "stopping"})
	}
	a.health.mu.RLock()
	names := make([]string, 0, len(a.health.checks))
	for n := range a.health.checks {
		names = append(names, n)
	}
	sort.Strings(names)
	fns := make([]func(context.Context) error, len(names))
	for i, n := range names {
		fns[i] = a.health.checks[n]
	}
	a.health.mu.RUnlock()

	results := make([]string, len(names))
	var wg sync.WaitGroup
	for i, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(c.Context(), 2*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				defer func() {
					if p := recover(); p != nil {
						done <- errPanicked
					}
				}()
				done <- fn(ctx)
			}()
			var err error
			select {
			case err = <-done:
			case <-ctx.Done():
				err = ctx.Err()
			}
			results[i] = "ok"
			if err != nil {
				results[i] = "fail"
				a.Logger.Error("readiness check failed", "check", names[i], "err", err)
			}
		}()
	}
	wg.Wait()
	status, code := "ok", http.StatusOK
	out := make(map[string]string, len(names))
	for i, n := range names {
		out[n] = results[i]
		if results[i] != "ok" {
			status, code = "fail", http.StatusServiceUnavailable
		}
	}
	return c.JSON(code, web.Map{"status": status, "checks": out})
}

type healthPanic struct{}

func (healthPanic) Error() string { return "the check panicked" }

var errPanicked error = healthPanic{}
