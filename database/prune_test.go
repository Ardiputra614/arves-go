package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/database"
)

func TestPrune(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	db.Exec(ctx, "DELETE FROM reviews") // reviews point at products without cascade
	q := database.For[Product](db)
	q.Where("category_id", 1).Delete(ctx)
	old := time.Now().UTC().AddDate(0, 0, -40)
	if n, err := database.For[Product](db).OnlyTrashed().Update(ctx, map[string]any{"deleted_at": old}); err != nil || n == 0 {
		t.Fatalf("age rows: %d %v", n, err)
	}
	database.For[Product](db).Where("category_id", 2).Delete(ctx) // deleted just now: must stay
	database.Prunable[Product](30)
	res, err := database.Prune(ctx, db)
	if err != nil {
		t.Fatal(errors.Unwrap(err))
	}
	if res["products"] == 0 {
		t.Fatalf("nothing pruned: %v", res)
	}
	left, _ := database.For[Product](db).OnlyTrashed().Count(ctx)
	if left == 0 {
		t.Fatal("recently deleted rows were pruned too")
	}
	if n, _ := database.For[Product](db).OnlyTrashed().Where("deleted_at", "<", time.Now().UTC().AddDate(0, 0, -30)).Count(ctx); n != 0 {
		t.Fatalf("old rows left: %d", n)
	}
}
