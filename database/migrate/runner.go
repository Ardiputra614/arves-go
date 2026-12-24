package migrate

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/errs"
)

// Migration is one change to the database with a way to undo it.
type Migration struct {
	Name string
	Up   func(s *Schema) error
	Down func(s *Schema) error
}

var (
	mu       sync.Mutex
	registry = map[string]Migration{}
)

// Register adds a migration. Names sort by time, so start them with a date:
// 2026_12_19_000001_create_products.
func Register(name string, up, down func(s *Schema) error) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[name]; dup {
		panic(fmt.Sprint(errs.New("ARV-MIG-001", name)))
	}
	registry[name] = Migration{Name: name, Up: up, Down: down}
}

// All returns registered migrations in run order.
func All() []Migration {
	mu.Lock()
	defer mu.Unlock()
	out := make([]Migration, 0, len(registry))
	for _, m := range registry {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Status is one migration and whether it has run.
type Status struct {
	Name  string
	Batch int // 0 means not run yet
}

func ensureTable(ctx context.Context, db *database.DB) error {
	s := &Schema{DB: db, Ctx: ctx}
	d := db.Dialect
	q := "CREATE TABLE IF NOT EXISTS " + d.Quote("migrations") + " (" +
		d.Quote("name") + " " + d.ColumnType(database.ColumnSpec{Kind: "string", Length: 191}) + " NOT NULL PRIMARY KEY, " +
		d.Quote("batch") + " " + d.ColumnType(database.ColumnSpec{Kind: "int"}) + " NOT NULL, " +
		d.Quote("ran_at") + " " + d.ColumnType(database.ColumnSpec{Kind: "datetime"}) + " NOT NULL)"
	if d.Name() == "sqlserver" {
		q = "IF OBJECT_ID('migrations', 'U') IS NULL CREATE TABLE" + strings.TrimPrefix(q, "CREATE TABLE IF NOT EXISTS")
	}
	return s.Exec(q)
}

func ran(ctx context.Context, db *database.DB) (map[string]int, error) {
	if err := ensureTable(ctx, db); err != nil {
		return nil, err
	}
	return readRan(ctx, db)
}

// readRan reads the migrations table, which must exist.
func readRan(ctx context.Context, db *database.DB) (map[string]int, error) {
	d := db.Dialect
	rows, err := db.Query(ctx, "SELECT "+d.Quote("name")+", "+d.Quote("batch")+" FROM "+d.Quote("migrations"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var n string
		var b int
		if err := rows.Scan(&n, &b); err != nil {
			return nil, err
		}
		out[n] = b
	}
	return out, rows.Err()
}

// StatusOf lists every migration and the batch it ran in.
func StatusOf(ctx context.Context, db *database.DB) ([]Status, error) {
	done, err := ran(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []Status
	for _, m := range All() {
		out = append(out, Status{Name: m.Name, Batch: done[m.Name]})
	}
	return out, nil
}

// Pending lists the registered migrations that have not run yet, in run
// order. It only reads: when the migrations table does not exist yet, every
// registered migration is pending. /readyz uses it, so a release whose code
// expects a newer database is not sent traffic.
func Pending(ctx context.Context, db *database.DB) ([]string, error) {
	all := All()
	if len(all) == 0 {
		return nil, nil
	}
	exists, err := (&Schema{DB: db, Ctx: ctx}).HasTable("migrations")
	if err != nil {
		return nil, err
	}
	done := map[string]int{}
	if exists {
		if done, err = readRan(ctx, db); err != nil {
			return nil, err
		}
	}
	var out []string
	for _, m := range all {
		if _, ok := done[m.Name]; !ok {
			out = append(out, m.Name)
		}
	}
	return out, nil
}

// Up runs every migration that has not run yet, as one new batch.
// Each migration runs in its own transaction where the database allows it.
func Up(ctx context.Context, db *database.DB) ([]string, error) {
	done, err := ran(ctx, db)
	if err != nil {
		return nil, err
	}
	batch := 0
	for _, b := range done {
		batch = max(batch, b)
	}
	batch++
	var applied []string
	d := db.Dialect
	for _, m := range All() {
		if _, ok := done[m.Name]; ok {
			continue
		}
		err := db.Transaction(ctx, func(tx *database.DB) error {
			if err := m.Up(&Schema{DB: tx, Ctx: ctx}); err != nil {
				return err
			}
			ins := "INSERT INTO " + d.Quote("migrations") + " (" + d.Quote("name") + ", " + d.Quote("batch") + ", " + d.Quote("ran_at") + ") VALUES (?, ?, ?)"
			_, err := tx.Exec(ctx, rebind(d, ins), m.Name, batch, time.Now().UTC())
			return err
		})
		if err != nil {
			return applied, errs.New("ARV-MIG-002", m.Name).Wrap(err)
		}
		applied = append(applied, m.Name)
	}
	return applied, nil
}

// Down undoes the last batch, or the last steps batches when steps > 1.
func Down(ctx context.Context, db *database.DB, steps int) ([]string, error) {
	done, err := ran(ctx, db)
	if err != nil {
		return nil, err
	}
	if steps < 1 {
		steps = 1
	}
	last := 0
	for _, b := range done {
		last = max(last, b)
	}
	all := All()
	d := db.Dialect
	var undone []string
	for i := len(all) - 1; i >= 0; i-- {
		m := all[i]
		b, ok := done[m.Name]
		if !ok || b <= last-steps {
			continue
		}
		if m.Down == nil {
			return undone, errs.New("ARV-MIG-003", m.Name)
		}
		err := db.Transaction(ctx, func(tx *database.DB) error {
			if err := m.Down(&Schema{DB: tx, Ctx: ctx}); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, rebind(d, "DELETE FROM "+d.Quote("migrations")+" WHERE "+d.Quote("name")+" = ?"), m.Name)
			return err
		})
		if err != nil {
			return undone, errs.New("ARV-MIG-002", m.Name).Wrap(err)
		}
		undone = append(undone, m.Name)
	}
	return undone, nil
}

func rebind(d database.Dialect, s string) string {
	n := 0
	out := []rune{}
	for _, r := range s {
		if r == '?' {
			n++
			out = append(out, []rune(d.Placeholder(n))...)
			continue
		}
		out = append(out, r)
	}
	return string(out)
}
