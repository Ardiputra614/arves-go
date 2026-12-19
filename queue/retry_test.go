package queue

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
)

func TestFailedAndRetry(t *testing.T) {
	raw, err := sql.Open("sqlite", "file:qretry?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(1)
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("test", raw, d)
	ctx := context.Background()
	RegisterMigrations()
	if _, err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, n := range []string{"a", "b"} {
		f := FailedJob{Name: n, Payload: "{}", Error: "boom", FailedAt: now}
		if err := database.For[FailedJob](db).Create(ctx, &f); err != nil {
			t.Fatal(err)
		}
	}
	q := NewDatabase(db, Options{})
	failed, err := q.Failed(ctx)
	if err != nil || len(failed) != 2 || failed[0].Name != "b" {
		t.Fatalf("failed list: %+v %v", failed, err)
	}
	if n, err := q.Retry(ctx, failed[1].ID); err != nil || n != 1 {
		t.Fatalf("retry one: %d %v", n, err)
	}
	if n, err := q.Retry(ctx); err != nil || n != 1 {
		t.Fatalf("retry all: %d %v", n, err)
	}
	jobs, _ := database.For[Job](db).OrderBy("id").Get(ctx)
	if len(jobs) != 2 || jobs[0].Name != "a" || jobs[1].Name != "b" {
		t.Fatalf("jobs back on queue: %+v", jobs)
	}
	if left, _ := q.Failed(ctx); len(left) != 0 {
		t.Fatalf("failed jobs left: %d", len(left))
	}
}
