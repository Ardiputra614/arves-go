package foundation

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/database/migrate"
)

func init() {
	migrate.Register("2026_12_24_000001_uji_migrasi_saat_start",
		func(s *migrate.Schema) error {
			return s.Create("uji_start", func(t *migrate.Table) { t.ID(); t.String("name") })
		},
		func(s *migrate.Schema) error { return s.Drop("uji_start") })
}

func dbApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("DB_CONNECTION", "sqlite")
	t.Setenv("DB_DSN", "file:"+t.Name()+"?mode=memory&cache=shared")
	a := newApp(t, cfg(), Options{})
	t.Cleanup(func() { _ = a.DB.Close() })
	return a
}

func readyz(a *App) (int, string) {
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	return w.Code, w.Body.String()
}

// A release whose migrations have not run must not look ready: its code
// would query tables and columns that are not there yet.
func TestReadyzWaitsForMigrations(t *testing.T) {
	a := dbApp(t)
	if code, body := readyz(a); code != 503 || !strings.Contains(body, `"migrations":"fail"`) || !strings.Contains(body, `"database":"ok"`) {
		t.Fatalf("before migrate: %d %s", code, body)
	}
	if _, err := migrate.Up(context.Background(), a.DB); err != nil {
		t.Fatal(err)
	}
	if code, body := readyz(a); code != 200 || !strings.Contains(body, `"migrations":"ok"`) {
		t.Fatalf("after migrate: %d %s", code, body)
	}
}

// Pending only reads: it must not create the migrations table.
func TestPendingCreatesNothing(t *testing.T) {
	a := dbApp(t)
	ctx := context.Background()
	p, err := migrate.Pending(ctx, a.DB)
	if err != nil || len(p) != len(migrate.All()) {
		t.Fatalf("pending %v, %v", p, err)
	}
	if ok, err := (&migrate.Schema{DB: a.DB, Ctx: ctx}).HasTable("migrations"); err != nil || ok {
		t.Fatalf("migrations table made by Pending: %v %v", ok, err)
	}
}

func TestMigrateOnStart(t *testing.T) {
	a := dbApp(t)
	ctx := context.Background()
	if err := a.MigrateOnStart(ctx); err != nil {
		t.Fatal(err)
	}
	if p, _ := migrate.Pending(ctx, a.DB); len(p) == 0 {
		t.Fatal("ran migrations without DB_MIGRATE_ON_START")
	}
	t.Setenv("DB_MIGRATE_ON_START", "true")
	if err := a.MigrateOnStart(ctx); err != nil {
		t.Fatal(err)
	}
	if p, err := migrate.Pending(ctx, a.DB); err != nil || len(p) != 0 {
		t.Fatalf("still pending: %v %v", p, err)
	}
	if code, body := readyz(a); code != 200 {
		t.Fatalf("readyz after start: %d %s", code, body)
	}
}
