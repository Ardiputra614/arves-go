package database_test

import (
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/errs"
)

// SQL injection attempts through every place a name or keyword goes into SQL.
func TestInjectionThroughNames(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	q := database.For[Product](db)
	evil := []string{`name"; DROP TABLE products; --`, "name) OR (1=1", "price DESC, (SELECT 1)", "", "1name", "na me", "name--"}
	for _, bad := range evil {
		checks := map[string]error{}
		_, checks["Where"] = q.Where(bad, 1).Get(ctx)
		_, checks["WhereIn"] = q.WhereIn(bad, 1).Get(ctx)
		_, checks["WhereNull"] = q.WhereNull(bad).Get(ctx)
		_, checks["OrderBy"] = q.OrderBy(bad).Get(ctx)
		_, checks["Select"] = q.Select(bad).Get(ctx)
		_, checks["Update"] = q.Where("id", 1).Update(ctx, map[string]any{bad: 1})
		_, checks["Count"] = q.Where(bad, 1).Count(ctx)
		for where, err := range checks {
			if e, ok := errs.As(err); !ok || e.Code != "ARV-DB-006" {
				t.Errorf("%s(%q): want ARV-DB-006, got %v", where, bad, err)
			}
		}
	}
	for _, op := range []string{"union", "= 1 OR 1=1 --", "in", "is"} {
		if _, err := q.Where("price", op, 1).Get(ctx); err == nil {
			t.Errorf("operator %q must be refused", op)
		}
	}
	// Values never become SQL.
	got, err := q.Where("name", "x' OR '1'='1").Get(ctx)
	if err != nil || len(got) != 0 {
		t.Fatalf("a value with quotes must be matched as text: %v %v", got, err)
	}
	if n, _ := q.Count(ctx); n != 3 {
		t.Fatalf("products table changed: %d rows", n)
	}
}

// A failed condition must never widen a delete or an update.
func TestWrongQueryWritesNothing(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	if _, err := database.For[Product](db).Where("price", "between", 1).Delete(ctx); err == nil {
		t.Fatal("a bad operator must fail the delete")
	}
	if _, err := database.For[Product](db).Where("price", "between", 1).Update(ctx, map[string]any{"name": "x"}); err == nil {
		t.Fatal("a bad operator must fail the update")
	}
	if n, _ := database.For[Product](db).Count(ctx); n != 3 {
		t.Fatalf("products deleted by a wrong query: %d left", n)
	}
	if n, _ := database.For[Review](db).Count(ctx); n != 2 {
		t.Fatalf("reviews soft deleted by a wrong query: %d left", n)
	}
	if n, _ := database.For[Product](db).Where("name", "x").Count(ctx); n != 0 {
		t.Fatal("rows renamed by a wrong query")
	}
}

func TestUpdateKeepsCallerMap(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	vals := map[string]any{"price": 1}
	if _, err := database.For[Product](db).Where("id", 1).Update(ctx, vals); err != nil {
		t.Fatal(err)
	}
	if len(vals) != 1 {
		t.Fatalf("Update changed the caller's map: %v", vals)
	}
}

func TestWhereNilMeansIsNull(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	if _, err := database.For[Product](db).Destroy(ctx, 3); err != nil {
		t.Fatal(err)
	}
	q := database.For[Product](db).WithTrashed()
	live, err := q.Where("deleted_at", nil).Count(ctx)
	if err != nil || live != 2 {
		t.Fatalf("Where(col, nil) should match NULL rows: %d %v", live, err)
	}
	gone, err := q.Where("deleted_at", "!=", nil).Count(ctx)
	if err != nil || gone != 1 {
		t.Fatalf("Where(col, !=, nil) should match non-NULL rows: %d %v", gone, err)
	}
}

func TestPaginationEdges(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	q := database.For[Product](db).OrderBy("id")
	// OFFSET without LIMIT must work on every database (PostgreSQL refused "LIMIT -1").
	rest, err := q.Offset(1).Get(ctx)
	if err != nil || len(rest) != 2 {
		t.Fatalf("offset only: %d %v", len(rest), err)
	}
	if got, err := q.Limit(-5).Offset(-5).Get(ctx); err != nil || len(got) != 3 {
		t.Fatalf("negative limit and offset are ignored: %d %v", len(got), err)
	}
	for _, page := range []int{-1, 0, 1, 1 << 40} {
		p, err := q.Paginate(ctx, page, 2)
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		if p.Total != 3 || p.LastPage != 2 {
			t.Fatalf("page %d: %+v", page, p)
		}
	}
	if s, _ := q.Offset(1).ToSQL(); strings.Contains(s, "LIMIT -1") && db.Dialect.Name() == "postgres" {
		t.Fatal(s)
	}
}

// Many goroutines building queries from one base must not share state.
func TestQueriesAreSafeToShare(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	base := database.For[Product](db).Where("price", ">", 0)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q := base.Where("category_id", 1+i%2).OrderBy("id")
			rows, err := q.Get(ctx)
			want := map[int]int{0: 2, 1: 1}[i%2]
			if err != nil || len(rows) != want {
				t.Errorf("goroutine %d: %d rows %v", i, len(rows), err)
			}
		}()
	}
	wg.Wait()
	if s, _ := base.ToSQL(); strings.Contains(s, "category_id") {
		t.Fatal("a derived query changed the base query")
	}
}

// Search text with % _ [ and ! must match itself, on every database.
func TestWhereContainsMatchesLiterally(t *testing.T) {
	db, ctx := setup(t)
	cat := Category{Name: "Umum"}
	if err := database.For[Category](db).Create(ctx, &cat); err != nil {
		t.Fatal(err)
	}
	names := []string{"Diskon 50%", "kode_a1", "Paket [A]", "Promo!", "Biasa 500"}
	for i, n := range names {
		p := Product{SKU: "W" + string(rune('A'+i)), Name: n, Price: 1, CategoryID: cat.ID}
		if err := database.For[Product](db).Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[string]int{"50%": 1, "%": 1, "_": 1, "[A]": 1, "!": 1, "500": 1, "diskon": 1, "zzz": 0}
	for text, want := range cases {
		n, err := database.For[Product](db).WhereContains(text, "name").Count(ctx)
		if err != nil || int(n) != want {
			t.Errorf("WhereContains(%q) = %d, %v; want %d", text, n, err, want)
		}
	}
	if n, _ := database.For[Product](db).WhereContains("a1", "name", "sku").Count(ctx); n != 1 {
		t.Errorf("search over two columns: %d", n)
	}
	if _, err := database.For[Product](db).WhereContains("x", "name; drop").Get(ctx); err == nil {
		t.Error("bad column name accepted")
	}
}

// Eager loading and bulk insert over more keys than one statement may carry
// (SQLite 999, SQL Server about 2100) are split into several statements.
func TestManyKeysAreSplitIntoBatches(t *testing.T) {
	db, ctx := setup(t)
	cats := make([]Category, 2300)
	for i := range cats {
		cats[i] = Category{Name: "kategori " + strconv.Itoa(i)}
	}
	if n, err := database.For[Category](db).CreateMany(ctx, cats); err != nil || n != 2300 {
		t.Fatalf("CreateMany: %d %v", n, err)
	}
	all, err := database.For[Category](db).OrderBy("id").Get(ctx)
	if err != nil || len(all) != 2300 {
		t.Fatalf("read back: %d %v", len(all), err)
	}
	last := all[len(all)-1]
	p := Product{SKU: "BATCH", Name: "terakhir", Price: 1, CategoryID: last.ID}
	if err := database.For[Product](db).Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	loaded, err := database.For[Category](db).With("Products").OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatalf("eager load over 2300 keys: %v", err)
	}
	if got := loaded[len(loaded)-1].Products; len(got) != 1 || got[0].SKU != "BATCH" {
		t.Fatalf("the last batch was not loaded: %+v", got)
	}
}
