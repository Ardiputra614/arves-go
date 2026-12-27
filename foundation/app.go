// Package foundation puts the pieces together into one app: config, router,
// views, middleware and the HTTP server.
//
//	cfg, err := config.Load()
//	if err != nil { errs.Exit(err) }
//	app, err := foundation.New(cfg, foundation.Options{Views: views, Public: public})
//	if err != nil { errs.Exit(err) }
//	app.Router.Get("/", home).Name("home")
//	errs.Exit(app.Run())
package foundation

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/cache"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/lang"
	"github.com/Ardiputra614/arves-go/mail"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/queue"
	"github.com/Ardiputra614/arves-go/realtime"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/schedule"
	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/view"
	"github.com/Ardiputra614/arves-go/web"
)

// Options are the parts of an app that come from your project.
type Options struct {
	// Views holds resources/views. Leave it nil for an API-only app.
	Views fs.FS
	// Funcs adds your own template helpers, such as a money formatter.
	Funcs template.FuncMap
	// Public holds files served at /assets, such as CSS, JS and images.
	Public fs.FS
	// CORS lets other sites call the app from a browser. Used mostly in API mode.
	CORS *middleware.CORSOptions
	// BodyLimit is the largest request body in bytes. Default 10 MB.
	BodyLimit int64
	// CSP replaces the default Content-Security-Policy.
	CSP string
	// Logger replaces the default logger: text while coding, JSON in
	// production (or when LOG_FORMAT=json).
	Logger *slog.Logger
	// Lang holds translation files such as en.json and id.json.
	Lang fs.FS
	// Untracked turns off the list of logged-in devices (the user_sessions
	// table, see auth.TrackDefault). Logging out then only clears the cookie
	// in that browser: a copy of it works until it expires.
	Untracked bool
}

// App is a running ARVES GO application.
type App struct {
	Config config.App
	Router *router.Router
	Kernel *web.Kernel
	Views  *view.Engine
	Logger *slog.Logger
	// DB is the default database connection, opened when DB_CONNECTION is set.
	DB *database.DB
	// Keys encrypts and signs with APP_KEY (and APP_PREVIOUS_KEYS).
	Keys *secure.Keyring
	// Cache is an in-memory cache. Swap it for another cache.Store.
	Cache cache.Store
	// Mailer sends email (MAIL_DRIVER=smtp) or logs it (default).
	Mailer mail.Mailer
	// Queue takes background jobs: QUEUE_DRIVER=database (needs the jobs
	// table, see queue.RegisterMigrations) or memory (default).
	Queue queue.Queue
	// Hub pushes realtime events to open pages.
	Hub *realtime.Hub
	// ScheduleInWeb runs the scheduled tasks inside Run. The environment
	// variable SCHEDULE_IN_WEB wins over it.
	ScheduleInWeb bool

	// Schedule runs tasks at set times with `arves schedule:work`.
	Schedule *schedule.Scheduler

	// Metrics counts requests when METRICS_ENABLED=true (nil otherwise);
	// it is served on /metrics, see middleware.Metrics.
	Metrics *middleware.Metrics

	commands  map[string]Command
	health    *healthChecks
	wraps     []func(http.Handler) http.Handler
	onStop    []func(ctx context.Context) error
	stateless []stateless
	cors      func(http.Handler) http.Handler
}

// Command is a custom command run with `go run . name args...`.
type Command func(a *App, args []string) error

// New builds the app. Routes are added to app.Router afterwards.
func New(cfg config.App, opt Options) (*App, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	log := opt.Logger
	if log == nil {
		level := slog.LevelInfo
		if cfg.Debug {
			level = slog.LevelDebug
		}
		opts := &slog.HandlerOptions{Level: level}
		var out io.Writer = os.Stderr
		if os.Getenv("LOG_CHANNEL") == "daily" {
			keep, _ := strconv.Atoi(os.Getenv("LOG_DAYS"))
			if keep <= 0 {
				keep = 14
			}
			out = &dailyFile{dir: filepath.Join("storage", "logs"), keep: keep}
		}
		if cfg.IsProduction() || os.Getenv("LOG_FORMAT") == "json" {
			log = slog.New(slog.NewJSONHandler(out, opts))
		} else {
			log = slog.New(slog.NewTextHandler(out, opts))
		}
	}
	k := &web.Kernel{Debug: cfg.Debug, API: cfg.API, Logger: log}
	if cfg.IsProduction() && cfg.Debug {
		log.Warn("APP_DEBUG=true in production: error details are shown to visitors; set APP_DEBUG=false")
	}
	a := &App{Config: cfg, Kernel: k, Logger: log}
	if opt.Lang != nil {
		if err := lang.Load(opt.Lang); err != nil {
			return nil, err
		}
	}
	if opt.Views != nil && !cfg.API {
		a.Views = view.New(opt.Views, view.Options{
			Reload:   !cfg.IsProduction(),
			Location: cfg.Location(),
			Assets:   opt.Public,
			Funcs:    opt.Funcs,
		})
		k.Views = a.Views
	}

	r := router.New(k)
	a.Router = r
	if a.Views != nil {
		a.Views.SetURL(r.URL)
	}

	limit := opt.BodyLimit
	if limit <= 0 {
		limit = 10 << 20
	}
	csp := opt.CSP
	if dev := os.Getenv("VITE_DEV_URL"); dev != "" && !cfg.IsProduction() && csp == "" {
		ws := "ws" + strings.TrimPrefix(dev, "http")
		csp = middleware.DefaultCSP + "; script-src 'self' " + dev + "; style-src 'self' 'unsafe-inline' " + dev + "; connect-src 'self' " + dev + " " + ws
	}
	proxies := "127.0.0.1/8,::1/128" // a proxy on this machine
	if v, ok := os.LookupEnv("TRUSTED_PROXIES"); ok {
		proxies = v
	}
	if err := checkProxies(cfg, proxies, log); err != nil {
		return nil, err
	}
	if config.Bool("METRICS_ENABLED", false) {
		a.Metrics = middleware.NewMetrics()
		r.Use(a.Metrics.Middleware)
	}
	r.Use(middleware.TrustProxies(strings.Split(proxies, ",")...), middleware.RequestID, middleware.Logger(log))
	if n, _ := strconv.Atoi(config.Env("AUTOBLOCK_LIMIT", "0")); n > 0 {
		r.Use(middleware.AutoBlock(middleware.AutoBlockOptions{Limit: n, Log: log}))
	}
	r.Use(
		middleware.SecureHeaders(cfg.IsProduction(), csp), hsts(cfg, log), middleware.BodyLimit(limit),
		a.serveStateless, middleware.Maintenance(MaintenanceFile))
	key := cfg.Key
	if key == "" {
		key = secure.RandomToken(32)
		log.Warn("APP_KEY is empty; sessions reset on every restart. Run: arves key:generate")
	}
	keys, err := secure.NewKeyring(key, os.Getenv("APP_PREVIOUS_KEYS"))
	if err != nil {
		return nil, errs.New("ARV-CFG-006").Wrap(err)
	}
	a.Keys = keys
	secure.SetDefault(keys)
	if n := config.WeakKeys(os.Getenv("APP_PREVIOUS_KEYS")); n > 0 && cfg.IsProduction() {
		log.Warn("APP_PREVIOUS_KEYS holds weak keys: whoever guesses one can forge sessions and signed links; remove them as soon as old data is re-encrypted", "weak", n)
	}
	if !cfg.API {
		r.Use(web.Sessions(keys, web.SessionOptions{Secure: cfg.IsProduction()}), web.CSRF)
		if !opt.Untracked {
			r.Use(auth.TrackDefault(func() *database.DB { return a.DB }, log, auth.TrackPolicy{Required: sessionsRequired(cfg)}))
		}
	}

	if dbc := database.ConfigFromEnv(""); dbc.Connection != "" {
		db, err := database.Open("default", dbc)
		if err != nil {
			return nil, err
		}
		db.Logger = log
		database.Add("default", db)
		a.DB = db
		if !cfg.API && !opt.Untracked {
			auth.RegisterMigrations() // user_sessions
		}
		if cfg.Debug {
			r.Use(database.DetectN1(log, 5))
		}
	}
	a.Cache = cache.NewMemory()
	a.Mailer = mail.FromEnv(log)
	a.Hub = realtime.NewHub()
	a.Schedule = schedule.New(cfg.Location(), log)
	if os.Getenv("QUEUE_DRIVER") == "database" && a.DB != nil {
		a.Queue = queue.NewDatabase(a.DB, queue.Options{Logger: log})
	} else {
		a.Queue = queue.NewMemory(context.Background(), queue.Options{Logger: log})
	}
	a.registerMailJob()

	if opt.CORS != nil {
		a.cors = middleware.CORS(*opt.CORS)
		r.Use(a.cors)
	}
	if opt.Public != nil {
		r.Static("/assets", opt.Public)
	}
	if a.Views != nil {
		// Files for {{arves_navigate}}; pages that do not use it never ask.
		r.Mount("/assets"+view.NavigatePath, view.NavigateHandler())
	}
	a.addHealthRoutes()
	if a.DB != nil {
		a.HealthCheck("database", a.DB.SQL().PingContext)
		a.HealthCheck("migrations", a.migrationsReady())
		if !cfg.API && !opt.Untracked && sessionsRequired(cfg) {
			a.HealthCheck("sessions", func(ctx context.Context) error {
				_, err := database.For[auth.Device](a.DB).Limit(1).Get(ctx)
				return err
			})
		}
	}
	if a.Metrics != nil {
		token := os.Getenv("METRICS_TOKEN")
		if token == "" && cfg.IsProduction() {
			// behind a proxy every visitor can look like this machine
			log.Warn("METRICS_TOKEN is empty, so /metrics is off in production; set METRICS_TOKEN")
		} else {
			r.Mount("/metrics", a.Metrics.Handler(token))
		}
	}
	return a, nil
}

// sessionsRequired reads SESSION_TRACKING: "required" refuses logged-in
// requests while logins cannot be tracked, "optional" lets them through. The
// default is required in production.
func sessionsRequired(cfg config.App) bool {
	switch strings.ToLower(config.Env("SESSION_TRACKING", "")) {
	case "required":
		return true
	case "optional":
		return false
	}
	return cfg.IsProduction()
}

func (a *App) runOnStop() (err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, fn := range a.onStop {
		if e := fn(ctx); e != nil {
			a.Logger.Error("stopping", "error", e)
			if err == nil {
				err = e
			}
		}
	}
	return err
}

// Signed is middleware that only lets through URLs made by a.Keys.SignURL
// that are untouched and not expired; others get 403.
func (a *App) Signed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.Keys.CheckURL(r.URL) {
			http.Error(w, "403 this link is invalid or has expired", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// MaintenanceFile is written by `arves down` and removed by `arves up`.
const MaintenanceFile = "storage/framework/down"

// Command adds a custom command, run with `go run . name` or `arves name`.
func (a *App) Command(name string, fn Command) {
	if a.commands == nil {
		a.commands = map[string]Command{}
	}
	a.commands[name] = fn
}

// Handler returns the app as an http.Handler, with everything added by Wrap.
// Run serves this; tests use it too.
func (a *App) Handler() http.Handler {
	h := http.Handler(a.Router)
	for i := len(a.wraps) - 1; i >= 0; i-- {
		h = a.wraps[i](h)
	}
	return h
}

// Wrap puts middleware around the whole app, before the URL is matched. Use
// it for what must see every request or may change its URL, such as
// middleware.Compress, middleware.TrimSlash and middleware.OneHost. The first
// one added runs first. Middleware for some pages belongs in a route group.
func (a *App) Wrap(mw ...func(http.Handler) http.Handler) { a.wraps = append(a.wraps, mw...) }

// OnStop runs fn when the server stops: after the last request and the
// scheduled tasks, before the database closes. Use it to finish work that
// runs in the background. All functions together get 30 seconds.
func (a *App) OnStop(fn func(ctx context.Context) error) { a.onStop = append(a.onStop, fn) }

// Run starts the server on PORT or APP_PORT and stops cleanly on Ctrl+C or SIGTERM,
// letting running requests finish for up to 10 seconds.
func (a *App) Run() error { return a.run(context.Background()) }

func (a *App) run(parent context.Context) error {
	if err := a.Router.Err(); err != nil {
		return err
	}
	addr := net.JoinHostPort("", strconv.Itoa(a.Config.Port))
	srv := &http.Server{
		Addr:              addr,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := a.MigrateOnStart(ctx); err != nil {
		return err
	}
	// Long-lived streams (SSE, WebSocket) end when the server starts to shut
	// down; srv.Shutdown alone would wait for them until its time runs out.
	// Ordinary requests keep their context and may finish.
	closing := make(chan struct{})
	srv.BaseContext = func(net.Listener) context.Context { return web.WithClosing(context.Background(), closing) }
	srv.RegisterOnShutdown(func() { close(closing) })
	stopping := func() {
		if a.health != nil {
			a.health.stopping.Store(true) // /readyz answers 503 from now on
		}
	}

	// SCHEDULE_IN_WEB=true runs the scheduled tasks in this process, for apps
	// without a separate `arves schedule:work`. Several servers? Use
	// Schedule.UseLock and OnOneServer, so each task runs once.
	scheduled := make(chan struct{})
	if config.Bool("SCHEDULE_IN_WEB", a.ScheduleInWeb) {
		go func() {
			defer close(scheduled)
			if err := a.Schedule.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				a.Logger.Error("the schedule stopped", "error", err)
			}
		}()
	} else {
		close(scheduled)
	}

	fail := make(chan error, 1)
	go func() {
		a.Logger.Info(fmt.Sprintf("%s running at http://localhost%s", a.Config.Name, addr), "env", a.Config.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fail <- errs.New("ARV-HTTP-001", addr).Wrap(err)
		}
	}()
	select {
	case err := <-fail:
		stop()
		<-scheduled
		return err
	case <-ctx.Done():
	}
	a.Logger.Info("stopping")
	stopping()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := srv.Shutdown(shutdown)
	<-scheduled
	if herr := a.runOnStop(); err == nil {
		err = herr
	}
	if a.DB != nil {
		if cerr := a.DB.Close(); err == nil {
			err = cerr
		}
	}
	return err
}
