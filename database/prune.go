package database

import (
	"context"
	"reflect"
	"sync"
	"time"
)

type prunable struct {
	table string
	run   func(ctx context.Context, db *DB) (int64, error)
}

var (
	pruneMu   sync.Mutex
	prunables []prunable
)

// Prunable marks a soft delete model whose deleted rows are removed for good
// after days, when `arves model:prune` (or database.Prune) runs. Schedule it
// daily. Rows that other tables still point at without ON DELETE CASCADE make
// the database refuse the delete; remove or cascade those children first.
//
//	database.Prunable[models.Product](30)
func Prunable[T any](days int) {
	var zero T
	m := metaOf(reflect.TypeOf(zero))
	pruneMu.Lock()
	defer pruneMu.Unlock()
	prunables = append(prunables, prunable{table: m.table, run: func(ctx context.Context, db *DB) (int64, error) {
		cutoff := time.Now().UTC().AddDate(0, 0, -days)
		// Pruning is maintenance across every tenant; with a tenant model it
		// used to fail with ARV-DB-017 because the command has no tenant.
		return For[T](db).WithoutTenant("model:prune").OnlyTrashed().Where("deleted_at", "<", cutoff).ForceDelete(ctx)
	}})
}

// Prune runs every Prunable model and returns how many rows each removed.
func Prune(ctx context.Context, db *DB) (map[string]int64, error) {
	pruneMu.Lock()
	list := append([]prunable{}, prunables...)
	pruneMu.Unlock()
	out := map[string]int64{}
	for _, p := range list {
		n, err := p.run(ctx, db)
		if err != nil {
			return out, err
		}
		out[p.table] = n
	}
	return out, nil
}
