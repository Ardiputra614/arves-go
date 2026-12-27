// Package database connects to PostgreSQL, MySQL, MariaDB, SQLite and
// (optionally) SQL Server, and gives a safe query builder on top.
//
// The database driver is your choice, so the core stays small. Import one:
//
//	import _ "modernc.org/sqlite"            // DB_CONNECTION=sqlite
//	import _ "github.com/jackc/pgx/v5/stdlib" // DB_CONNECTION=postgres
//	import _ "github.com/go-sql-driver/mysql" // DB_CONNECTION=mysql or mariadb
//	import _ "github.com/microsoft/go-mssqldb" // DB_CONNECTION=sqlserver
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/errs"
)

// Config is one connection. Read and Write may point to different servers.
type Config struct {
	Connection string // sqlite, postgres, mysql, mariadb, sqlserver
	Driver     string // database/sql driver name; guessed from Connection when empty
	DSN        string // write (and read, when ReadDSN is empty)
	ReadDSN    string // optional read replica
	MaxOpen    int
	MaxIdle    int
	MaxLife    time.Duration
	SlowQuery  time.Duration // queries slower than this are logged; 0 = 500ms

	err error // what was wrong with DATABASE_URL, for Open
}

// ConfigFromEnv reads DB_CONNECTION, DB_DSN, DB_READ_DSN, DB_DRIVER and
// DB_MAX_OPEN. With a prefix such as "REPORTS", it reads DB_REPORTS_CONNECTION
// and so on, for a second named connection.
//
// Without DB_DSN the default connection comes from what a hosting panel sets:
// DATABASE_URL (postgres://user:pass@host/name; the scheme picks the
// connection), or DB_CONNECTION with DB_HOST, DB_PORT, DB_DATABASE,
// DB_USERNAME and DB_PASSWORD.
func ConfigFromEnv(prefix string) Config {
	k := func(s string) string {
		if prefix == "" {
			return "DB_" + s
		}
		return "DB_" + prefix + "_" + s
	}
	maxOpen, _ := strconv.Atoi(os.Getenv(k("MAX_OPEN")))
	c := Config{
		Connection: os.Getenv(k("CONNECTION")),
		Driver:     os.Getenv(k("DRIVER")),
		DSN:        os.Getenv(k("DSN")),
		ReadDSN:    os.Getenv(k("READ_DSN")),
		MaxOpen:    maxOpen,
	}
	if prefix == "" {
		c.fromPanel()
	}
	return c
}

var driverGuess = map[string][]string{
	"sqlite":    {"sqlite", "sqlite3"},
	"postgres":  {"pgx", "postgres"},
	"mysql":     {"mysql"},
	"mariadb":   {"mysql"},
	"sqlserver": {"sqlserver", "mssql"},
}

var driverHint = map[string]string{
	"sqlite":    "modernc.org/sqlite",
	"postgres":  "github.com/jackc/pgx/v5/stdlib",
	"mysql":     "github.com/go-sql-driver/mysql",
	"mariadb":   "github.com/go-sql-driver/mysql",
	"sqlserver": "github.com/microsoft/go-mssqldb",
}

// executor is what *sql.DB and *sql.Tx have in common.
type executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// DB is an open connection pool, or a transaction made from one.
type DB struct {
	Name    string
	Dialect Dialect
	write   *sql.DB
	read    *sql.DB
	tx      *sql.Tx
	slow    time.Duration
	Logger  *slog.Logger

	hooks     *changeHooks
	cross     *crossHooks // OnCrossTenant
	pending   *[]Change   // set inside Transaction; fired after commit
	pendingMu *sync.Mutex
}

// Open connects and pings the database once.
func Open(name string, c Config) (*DB, error) {
	if c.err != nil {
		return nil, c.err
	}
	d, ok := DialectFor(c.Connection)
	if !ok {
		return nil, errs.New("ARV-DB-001", c.Connection)
	}
	if c.DSN == "" {
		return nil, errs.New("ARV-CFG-001", "DB_DSN")
	}
	driver := c.Driver
	if driver == "" {
		for _, g := range driverGuess[d.Name()] {
			if slices.Contains(sql.Drivers(), g) {
				driver = g
				break
			}
		}
	}
	if driver == "" || !slices.Contains(sql.Drivers(), driver) {
		return nil, errs.New("ARV-DB-002", d.Name(), driverHint[d.Name()])
	}
	open := func(dsn string) (*sql.DB, error) {
		db, err := sql.Open(driver, utcSession(d.Name(), dsn))
		if err != nil {
			return nil, err
		}
		// Bounded by default: an unlimited pool can use up the database's
		// connections (PostgreSQL allows 100) when traffic spikes on a small
		// server. DB_MAX_OPEN changes it.
		maxOpen := c.MaxOpen
		if maxOpen <= 0 {
			maxOpen = 10
		}
		db.SetMaxOpenConns(maxOpen)
		maxIdle := c.MaxIdle
		if maxIdle <= 0 {
			maxIdle = min(5, maxOpen)
		}
		db.SetMaxIdleConns(maxIdle)
		db.SetConnMaxLifetime(orDur(c.MaxLife, 30*time.Minute))
		db.SetConnMaxIdleTime(5 * time.Minute) // give memory back when quiet
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			db.Close()
			return nil, errs.New("ARV-DB-003", name).Wrap(err)
		}
		return db, nil
	}
	w, err := open(c.DSN)
	if err != nil {
		return nil, err
	}
	r := w
	if c.ReadDSN != "" {
		if r, err = open(c.ReadDSN); err != nil {
			w.Close()
			return nil, err
		}
	}
	return &DB{Name: name, Dialect: d, write: w, read: r, slow: orDur(c.SlowQuery, 500*time.Millisecond), hooks: &changeHooks{}, cross: &crossHooks{}}, nil
}

// Wrap uses an existing *sql.DB, for tests or custom setups.
func Wrap(name string, sqldb *sql.DB, d Dialect) *DB {
	return &DB{Name: name, Dialect: d, write: sqldb, read: sqldb, slow: 500 * time.Millisecond, hooks: &changeHooks{}, cross: &crossHooks{}}
}

// SQL returns the write pool for anything the builder does not cover.
func (db *DB) SQL() *sql.DB { return db.write }

// Primary is db with its reads sent to the write server too, for what must
// see the last write at once: a read server (DB_READ_DSN) can lag behind.
func (db *DB) Primary() *DB {
	p := *db
	p.read = db.write
	return &p
}

// Close closes the pools.
func (db *DB) Close() error {
	if db.read != db.write {
		db.read.Close()
	}
	return db.write.Close()
}

// Transaction runs fn inside a transaction. It commits when fn returns nil and
// rolls back on an error or a panic.
func (db *DB) Transaction(ctx context.Context, fn func(tx *DB) error) (err error) {
	if db.tx != nil {
		return fn(db) // already inside one
	}
	tx, err := db.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	inner := *db
	inner.tx = tx
	inner.pending = &[]Change{}
	inner.pendingMu = &sync.Mutex{}
	defer func() {
		if p := recover(); p != nil {
			tx.Rollback()
			panic(p)
		}
		if err != nil {
			tx.Rollback()
			return
		}
		if err = tx.Commit(); err == nil {
			db.fire(ctx, *inner.pending)
		}
	}()
	return fn(&inner)
}

func (db *DB) exec(ctx context.Context, write bool) executor {
	if db.tx != nil {
		return db.tx
	}
	if write {
		return db.write
	}
	return db.read
}

// anyMarks lets raw SQL use ? on every database, like the query builder:
// "?" becomes $1 on PostgreSQL and @p1 on SQL Server. SQL that already uses
// the database's own marks, or has no values, stays as it is.
func (db *DB) anyMarks(query string, args []any) string {
	if len(args) == 0 || strings.Contains(query, db.Dialect.Placeholder(1)) {
		return query
	}
	return rebind(db.Dialect, query)
}

// Exec runs a write statement with bound values, written as ? on every
// database.
func (db *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	query = db.anyMarks(query, args)
	args = utcArgs(args)
	start := time.Now()
	res, err := db.exec(ctx, true).ExecContext(ctx, query, args...)
	db.record(ctx, query, start, err)
	return res, wrapQuery(err, query)
}

// Query runs a read statement with bound values, written as ? on every
// database.
func (db *DB) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	query = db.anyMarks(query, args)
	args = utcArgs(args)
	start := time.Now()
	rows, err := db.exec(ctx, false).QueryContext(ctx, query, args...)
	db.record(ctx, query, start, err)
	return rows, wrapQuery(err, query)
}

func wrapQuery(err error, query string) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	if len(query) > 60 {
		query = query[:60] + "…"
	}
	return errs.New("ARV-DB-004", query).Wrap(err)
}

func (db *DB) record(ctx context.Context, query string, start time.Time, err error) {
	took := time.Since(start)
	if t := trackerFrom(ctx); t != nil {
		t.add(query)
	}
	if db.Logger != nil && err == nil && took > db.slow {
		db.Logger.Warn("slow query", "ms", took.Milliseconds(), "sql", query)
	}
}

// Times are stored in UTC and shown in APP_TIMEZONE by the view helpers.
func utcArgs(args []any) []any {
	for i, a := range args {
		switch t := a.(type) {
		case time.Time:
			args[i] = t.UTC()
		case *time.Time:
			if t != nil {
				u := t.UTC()
				args[i] = &u
			}
		}
	}
	return args
}

func orDur(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

// ---- named connections ----

var (
	mu    sync.RWMutex
	conns = map[string]*DB{}
)

// Add registers a connection under a name. The first one becomes the default.
func Add(name string, db *DB) {
	mu.Lock()
	defer mu.Unlock()
	conns[name] = db
	if _, ok := conns["default"]; !ok {
		conns["default"] = db
	}
}

// Use returns a named connection, or the default one for "".
func Use(name string) (*DB, error) {
	if name == "" {
		name = "default"
	}
	mu.RLock()
	defer mu.RUnlock()
	db, ok := conns[name]
	if !ok {
		return nil, errs.New("ARV-DB-005", name)
	}
	return db, nil
}

// Default returns the default connection and panics when none was added,
// because that is a setup mistake found on the first request while coding.
func Default() *DB {
	db, err := Use("")
	if err != nil {
		panic(fmt.Sprint(err))
	}
	return db
}
