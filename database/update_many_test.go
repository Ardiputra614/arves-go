package database_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/errs"
)

func TestUpdateMany(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	q := database.For[Product](db)

	var changes []database.Change
	db.OnChange(func(_ context.Context, c database.Change) { changes = append(changes, c) })

	// Each row its own values and its own columns, in one query.
	track := database.TrackQueries(ctx)
	n, err := q.UpdateMany(track, map[int64]map[string]any{
		1: {"price": int64(19000)},
		2: {"price": int64(13000), "name": "Teh Manis"},
		3: {"note": "pedas"},
		9: {"price": int64(1)},
	})
	if err != nil || n != 3 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	queries := 0
	for _, c := range database.QueryCounts(track) {
		queries += c
	}
	if queries != 1 {
		t.Errorf("queries = %d, want 1", queries)
	}
	want := []string{"Kopi 19000 ", "Teh Manis 13000 ", "Nasi Goreng 28000 pedas"}
	all, err := q.Select("id", "name", "price", "note").OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range all {
		if got := fmt.Sprintf("%s %d %s", p.Name, p.Price, p.Note); got != want[i] {
			t.Errorf("row %d = %q, want %q", i+1, got, want[i])
		}
	}
	if len(changes) != 1 || changes[0].Action != "updated" || changes[0].Count != 3 {
		t.Errorf("changes = %+v", changes)
	}

	// Conditions on the query still limit which rows change, OrWhere included.
	n, err = q.Where("category_id", 2).OrWhere("sku", "T1").UpdateMany(ctx, map[int64]map[string]any{
		1: {"price": int64(5)}, 2: {"price": int64(6)}, 3: {"price": int64(7)},
	})
	if err != nil || n != 2 {
		t.Fatalf("scoped: n=%d err=%v", n, err)
	}
	if p, _ := q.Find(ctx, 1); p.Price != 19000 {
		t.Errorf("row outside the conditions changed: %d", p.Price)
	}

	// Soft deleted rows are left alone.
	if _, err := q.Where("id", 3).Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err = q.UpdateMany(ctx, map[int64]map[string]any{3: {"price": int64(8)}}); err != nil || n != 0 {
		t.Fatalf("trashed: n=%d err=%v", n, err)
	}

	if n, err = q.UpdateMany(ctx, nil); err != nil || n != 0 {
		t.Fatalf("empty: n=%d err=%v", n, err)
	}
	_, err = q.UpdateMany(ctx, map[int64]map[string]any{1: {"price = 0; --": 1}})
	if e, ok := errs.As(err); !ok || e.Code != "ARV-DB-006" {
		t.Fatalf("want ARV-DB-006, got %v", err)
	}
}

// More rows than fit in one statement are split, and every row is saved.
func TestUpdateManyBatches(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	q := database.For[Product](db)
	rows := make([]Product, 1500)
	for i := range rows {
		rows[i] = Product{SKU: fmt.Sprintf("B%d", i), Name: "Barang", CategoryID: 1}
	}
	if _, err := q.CreateMany(ctx, rows); err != nil {
		t.Fatal(err)
	}
	all, err := q.Where("name", "Barang").Select("id").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	changes := map[int64]map[string]any{}
	for _, p := range all {
		changes[p.ID] = map[string]any{"price": p.ID * 10, "note": fmt.Sprint(p.ID)}
	}
	if n, err := q.UpdateMany(ctx, changes); err != nil || n != 1500 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	got, err := q.Where("name", "Barang").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got {
		if p.Price != p.ID*10 || p.Note != fmt.Sprint(p.ID) {
			t.Fatalf("row %d: price %d note %q", p.ID, p.Price, p.Note)
		}
	}
}
