package foundation

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/Ardiputra614/arves-go/database/migrate"
)

// MigrateOnStart runs the migrations that have not run yet when
// DB_MIGRATE_ON_START=true, and does nothing otherwise. Run calls it before
// the server listens; an app with its own serve function calls it there too.
//
// Use it where the deploy tool has no release command (ARVEDEPLOY): the new
// release brings its database up to date before it answers its health
// check, while the old release keeps serving. Migrations must therefore be
// additive (new tables and columns the old code ignores). Start one process
// at a time with it on; for a slow migration, such as an index on a very
// large table, run "migrate" by hand first.
func (a *App) MigrateOnStart(ctx context.Context) error {
	if a.DB == nil || !envOn("DB_MIGRATE_ON_START") {
		return nil
	}
	done, err := migrate.Up(ctx, a.DB)
	for _, n := range done {
		a.Logger.Info("migrated", "migration", n)
	}
	return err
}

// migrationsReady is the "migrations" readiness check: /readyz answers 503
// while a registered migration has not run, because the code would then
// query tables or columns that do not exist yet. Once every migration has
// run, the answer is remembered and the check costs nothing.
func (a *App) migrationsReady() func(context.Context) error {
	var allRan atomic.Bool
	return func(ctx context.Context) error {
		if allRan.Load() {
			return nil
		}
		pending, err := migrate.Pending(ctx, a.DB)
		if err != nil {
			return err
		}
		if len(pending) > 0 {
			return fmt.Errorf("%d migration(s) not run yet, first %s; run migrate or set DB_MIGRATE_ON_START=true", len(pending), pending[0])
		}
		allRan.Store(true)
		return nil
	}
}

func envOn(key string) bool {
	v, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(key)))
	return err == nil && v
}
