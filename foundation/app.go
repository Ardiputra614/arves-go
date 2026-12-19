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
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/view"
	"github.com/Ardiputra614/arves-go/web"
)

// Options are the parts of an app that come from your project.
type Options struct {
	// Views holds resources/views. Leave it nil for an API-only app.
	Views fs.FS
	// Public holds files served at /assets, such as CSS, JS and images.
	Public fs.FS
	// CORS lets other sites call the app from a browser. Used mostly in API mode.
	CORS *middleware.CORSOptions
	// BodyLimit is the largest request body in bytes. Default 10 MB.
	BodyLimit int64
	// CSP replaces the default Content-Security-Policy.
	CSP string
	// Logger replaces the default logger, which writes text to stderr.
	Logger *slog.Logger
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
}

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
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	}
	k := &web.Kernel{Debug: cfg.Debug, API: cfg.API, Logger: log}
	a := &App{Config: cfg, Kernel: k, Logger: log}
	if opt.Views != nil && !cfg.API {
		a.Views = view.New(opt.Views, view.Options{
			Reload:   !cfg.IsProduction(),
			Location: cfg.Location(),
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
	r.Use(middleware.RequestID, middleware.Logger(log),
		middleware.SecureHeaders(cfg.IsProduction(), opt.CSP), middleware.BodyLimit(limit))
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
	if !cfg.API {
		r.Use(web.Sessions(keys, web.SessionOptions{Secure: cfg.IsProduction()}), web.CSRF)
	}

	if dbc := database.ConfigFromEnv(""); dbc.Connection != "" {
		db, err := database.Open("default", dbc)
		if err != nil {
			return nil, err
		}
		db.Logger = log
		database.Add("default", db)
		a.DB = db
		if cfg.Debug {
			r.Use(database.DetectN1(log, 5))
		}
	}
	if opt.CORS != nil {
		r.Use(middleware.CORS(*opt.CORS))
	}
	if opt.Public != nil {
		r.Static("/assets", opt.Public)
	}
	r.Get("/healthz", func(c *web.Context) error {
		return c.JSON(http.StatusOK, web.Map{"status": "ok", "app": cfg.Name})
	}).Name("healthz")
	return a, nil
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

// Handler returns the app as an http.Handler, handy for tests.
func (a *App) Handler() http.Handler { return a.Router }

// Run starts the server on APP_PORT and stops cleanly on Ctrl+C or SIGTERM,
// letting running requests finish for up to 10 seconds.
func (a *App) Run() error {
	if err := a.Router.Err(); err != nil {
		return err
	}
	addr := net.JoinHostPort("", strconv.Itoa(a.Config.Port))
	srv := &http.Server{
		Addr:              addr,
		Handler:           a.Router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	fail := make(chan error, 1)
	go func() {
		a.Logger.Info(fmt.Sprintf("%s running at http://localhost%s", a.Config.Name, addr), "env", a.Config.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fail <- errs.New("ARV-HTTP-001", addr).Wrap(err)
		}
	}()
	select {
	case err := <-fail:
		return err
	case <-ctx.Done():
	}
	a.Logger.Info("stopping")
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}
