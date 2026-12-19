// Package seed fills the database with starting or sample data.
//
//	seed.Register("categories", func(ctx context.Context, db *database.DB) error {
//	    _, err := database.For[models.Category](db).CreateMany(ctx, []models.Category{
//	        {Name: "Minuman"}, {Name: "Makanan"},
//	    })
//	    return err
//	})
//
// Factories make many fake rows for tests and demos:
//
//	products := seed.Factory(func(i int) models.Product {
//	    return models.Product{Name: fmt.Sprintf("Produk %d", i), Price: 10000 + int64(i)*500}
//	})
//	products.Count(50).Create(ctx, db)
package seed

import (
	"context"
	"sort"
	"sync"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/errs"
)

// Seeder fills some tables.
type Seeder func(ctx context.Context, db *database.DB) error

var (
	mu    sync.Mutex
	order []string
	all   = map[string]Seeder{}
)

// Register adds a seeder. Seeders run in the order they were registered.
func Register(name string, fn Seeder) {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := all[name]; !ok {
		order = append(order, name)
	}
	all[name] = fn
}

// Names lists registered seeders in run order.
func Names() []string {
	mu.Lock()
	defer mu.Unlock()
	return append([]string{}, order...)
}

// Run runs the named seeders, or all of them when names is empty, each in a
// transaction.
func Run(ctx context.Context, db *database.DB, names ...string) error {
	if len(names) == 0 {
		names = Names()
	}
	for _, n := range names {
		mu.Lock()
		fn, ok := all[n]
		mu.Unlock()
		if !ok {
			known := Names()
			sort.Strings(known)
			return errs.New("ARV-SEED-001", n)
		}
		if err := db.Transaction(ctx, func(tx *database.DB) error { return fn(ctx, tx) }); err != nil {
			return err
		}
	}
	return nil
}

// Maker builds fake rows of T.
type Maker[T any] struct {
	make  func(i int) T
	count int
	edit  []func(*T)
}

// Factory starts a maker. make gets the row number, from 1.
func Factory[T any](make func(i int) T) *Maker[T] { return &Maker[T]{make: make, count: 1} }

// Count sets how many rows to build.
func (m *Maker[T]) Count(n int) *Maker[T] { c := *m; c.count = n; return &c }

// With changes every built row, for example to set a category.
func (m *Maker[T]) With(fn func(*T)) *Maker[T] {
	c := *m
	c.edit = append(append([]func(*T){}, m.edit...), fn)
	return &c
}

// Make builds the rows without saving them.
func (m *Maker[T]) Make() []T {
	out := make([]T, m.count)
	for i := range out {
		out[i] = m.make(i + 1)
		for _, e := range m.edit {
			e(&out[i])
		}
	}
	return out
}

// Create builds and saves the rows with one batched insert.
func (m *Maker[T]) Create(ctx context.Context, db *database.DB) ([]T, error) {
	rows := m.Make()
	_, err := database.For[T](db).CreateMany(ctx, rows)
	return rows, err
}
