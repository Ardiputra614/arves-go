package database

import (
	"context"
	"sync"
)

// Change tells listeners that rows of a table were written. IDs is filled
// for Create and Save; mass writes only give Count.
type Change struct {
	Table  string  `json:"table"`
	Action string  `json:"action"` // created, saved, updated, deleted, restored
	IDs    []int64 `json:"ids,omitempty"`
	Count  int64   `json:"count"`
}

type changeHooks struct {
	mu  sync.RWMutex
	fns []func(context.Context, Change)
}

// OnChange runs fn after every write through the query builder: Create,
// CreateMany, Upsert, Save, Update, UpdateMany,
// Delete, Restore and ForceDelete. Inside a
// Transaction, fn runs only after the commit, and not at all on rollback.
// Raw Exec calls are not seen. Keep fn quick; it runs in the request.
//
//	app.DB.OnChange(func(ctx context.Context, c database.Change) {
//	    app.Hub.Publish(c.Table, c.Action, c)
//	})
func (db *DB) OnChange(fn func(ctx context.Context, c Change)) {
	if db.hooks == nil {
		db.hooks = &changeHooks{}
	}
	db.hooks.mu.Lock()
	db.hooks.fns = append(db.hooks.fns, fn)
	db.hooks.mu.Unlock()
}

func (db *DB) changed(ctx context.Context, c Change) {
	if db.hooks == nil {
		return
	}
	if db.pending != nil {
		db.pendingMu.Lock()
		*db.pending = append(*db.pending, c)
		db.pendingMu.Unlock()
		return
	}
	db.fire(ctx, []Change{c})
}

func (db *DB) fire(ctx context.Context, cs []Change) {
	if db.hooks == nil || len(cs) == 0 {
		return
	}
	db.hooks.mu.RLock()
	fns := append([]func(context.Context, Change){}, db.hooks.fns...)
	db.hooks.mu.RUnlock()
	for _, c := range cs {
		for _, fn := range fns {
			fn(ctx, c)
		}
	}
}
