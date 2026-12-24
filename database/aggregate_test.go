package database_test

import (
	"sync"
	"testing"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
)

type aggItem struct {
	database.Model
	Status string  `db:"status"`
	Price  float64 `db:"price"`
	Stock  int64   `db:"stock"`
}

func (aggItem) TableName() string { return "agg_items" }

func TestAggregatesIncrementAndRawMarks(t *testing.T) {
	db, ctx := setup(t)
	s := &migrate.Schema{DB: db, Ctx: ctx}
	_ = s.DropIfExists("agg_items")
	if err := s.Create("agg_items", func(tb *migrate.Table) {
		tb.ID()
		tb.String("status", 20).Index()
		tb.Decimal("price", 12, 2)
		tb.Integer("stock")
		tb.Timestamps()
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DropIfExists("agg_items") })

	if v, err := database.For[aggItem](db).Sum(ctx, "price"); err != nil || v != 0 {
		t.Fatal("empty sum:", v, err)
	}
	for _, it := range []aggItem{{Status: "baru", Price: 10.5, Stock: 1}, {Status: "baru", Price: 20, Stock: 2}, {Status: "lunas", Price: 5, Stock: 100}} {
		if err := database.For[aggItem](db).Create(ctx, &it); err != nil {
			t.Fatal(err)
		}
	}
	q := func() *database.Query[aggItem] { return database.For[aggItem](db) }
	near := func(what string, got float64, err error, want float64) {
		t.Helper()
		if err != nil || got < want-0.001 || got > want+0.001 {
			t.Errorf("%s: %v %v, want %v", what, got, err, want)
		}
	}
	v, err := q().Where("status", "baru").Sum(ctx, "price")
	near("sum", v, err, 30.5)
	v, err = q().Where("status", "baru").Avg(ctx, "stock")
	near("avg", v, err, 1.5)
	v, err = q().Min(ctx, "price")
	near("min", v, err, 5)
	v, err = q().Max(ctx, "stock")
	near("max", v, err, 100)
	by, err := q().CountBy(ctx, "status")
	if err != nil || by["baru"] != 2 || by["lunas"] != 1 {
		t.Error("count by:", by, err)
	}
	if _, err := q().Sum(ctx, "price) FROM agg_items; --"); err == nil {
		t.Error("a column name with SQL in it was accepted")
	}

	// two requests at once: every change counts, and the guard holds
	var wg sync.WaitGroup
	var mu sync.Mutex
	taken := int64(0)
	for range 8 {
		wg.Go(func() {
			n, err := q().Where("status", "lunas").Where("stock", ">", 95).Increment(ctx, "stock", -1)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			taken += n
			mu.Unlock()
		})
	}
	wg.Wait()
	v, err = q().Where("status", "lunas").Sum(ctx, "stock")
	near("after increment", v, err, 95)
	if taken != 5 {
		t.Error("changed rows:", taken)
	}

	// ? works in raw SQL on every database, and in strings it stays
	rows, err := db.Query(ctx, "SELECT COUNT(*) FROM agg_items WHERE status = ? AND price > ? AND '?' = '?'", "baru", 15)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	for rows.Next() {
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
	}
	rows.Close()
	if n != 1 {
		t.Error("raw query:", n)
	}

	first, err := q().Where("price", 5).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := database.Taken[aggItem](ctx, db, "status", "lunas", 0); err != nil || !ok {
		t.Error("taken:", ok, err)
	}
	if ok, err := database.Taken[aggItem](ctx, db, "status", "lunas", first.ID); err != nil || ok {
		t.Error("taken by itself:", ok, err)
	}

	for _, c := range []struct {
		what string
		fn   func(string, string) (bool, error)
		name string
		want bool
	}{{"column", s.HasColumn, "price", true}, {"column", s.HasColumn, "harga", false}, {"index", s.HasIndex, "agg_items_status_index", true}, {"index", s.HasIndex, "lain", false}} {
		if ok, err := c.fn("agg_items", c.name); err != nil || ok != c.want {
			t.Errorf("%s %s: %v %v", c.what, c.name, ok, err)
		}
	}
}

// The database's own clock writes UTC, whatever the server is set to.
func TestDatabaseClockIsUTC(t *testing.T) {
	db, ctx := setup(t)
	q := map[string]string{
		"postgres": "SELECT CASE WHEN current_setting('TimeZone') = 'UTC' THEN 1 ELSE 0 END",
		"mysql":    "SELECT CASE WHEN @@session.time_zone = '+00:00' THEN 1 ELSE 0 END",
		"mariadb":  "SELECT CASE WHEN @@session.time_zone = '+00:00' THEN 1 ELSE 0 END",
	}[db.Dialect.Name()]
	if q == "" {
		t.Skip("this database has no session time zone")
	}
	rows, err := db.Query(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
	}
	if n != 1 {
		t.Fatal("the session does not run in UTC")
	}
}
