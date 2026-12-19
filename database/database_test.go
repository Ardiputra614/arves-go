package database_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/database/seed"
	"github.com/Ardiputra614/arves-go/errs"
)

type Category struct {
	database.Model
	Name     string    `db:"name"`
	Products []Product `rel:"has_many"`
}

func (Category) TableName() string { return "categories" }

type Tag struct {
	database.Model
	Name string `db:"name"`
}

type Product struct {
	database.Model
	database.SoftDeletes
	SKU        string    `db:"sku"`
	Name       string    `db:"name"`
	Price      int64     `db:"price"`
	CategoryID int64     `db:"category_id"`
	Note       string    `db:"note"`
	Category   *Category `rel:"belongs_to"`
	Tags       []Tag     `rel:"many_to_many,pivot=product_tags"`
	Reviews    []Review  `rel:"has_many,cascade_soft"`
}

type Review struct {
	database.Model
	database.SoftDeletes
	ProductID int64  `db:"product_id"`
	Body      string `db:"body"`
}

func init() {
	migrate.Register("2026_01_01_000001_create_categories",
		func(s *migrate.Schema) error {
			return s.Create("categories", func(t *migrate.Table) { t.ID(); t.String("name", 80); t.Timestamps() })
		},
		func(s *migrate.Schema) error { return s.Drop("categories") })
	migrate.Register("2026_01_01_000002_create_products",
		func(s *migrate.Schema) error {
			if err := s.Create("products", func(t *migrate.Table) {
				t.ID()
				t.String("sku", 40).Unique()
				t.String("name", 120)
				t.BigInteger("price").Default(0)
				t.ForeignID("category_id").Constrained().OnDelete("cascade")
				t.Text("note").Nullable()
				t.Timestamps()
				t.SoftDeletes()
			}); err != nil {
				return err
			}
			if err := s.Create("tags", func(t *migrate.Table) { t.ID(); t.String("name"); t.Timestamps() }); err != nil {
				return err
			}
			if err := s.Create("product_tags", func(t *migrate.Table) {
				t.ForeignID("product_id").Constrained().OnDelete("cascade")
				t.ForeignID("tag_id").Constrained().OnDelete("cascade")
				t.Unique("product_id", "tag_id")
			}); err != nil {
				return err
			}
			return s.Create("reviews", func(t *migrate.Table) {
				t.ID()
				t.ForeignID("product_id").Constrained()
				t.Text("body")
				t.Timestamps()
				t.SoftDeletes()
			})
		},
		func(s *migrate.Schema) error {
			for _, t := range []string{"reviews", "product_tags", "tags", "products"} {
				if err := s.Drop(t); err != nil {
					return err
				}
			}
			return nil
		})
}

func setup(t *testing.T) (*database.DB, context.Context) {
	t.Helper()
	ctx := context.Background()
	if kind := os.Getenv("ARVES_TEST_DB"); kind != "" {
		db, err := database.Open("test", database.Config{Connection: kind, DSN: os.Getenv("ARVES_TEST_DSN"), MaxOpen: 4})
		if err != nil {
			t.Fatal(err)
		}
		reset := func() {
			migrate.Down(ctx, db, 1000)
			db.Exec(ctx, "DROP TABLE IF EXISTS "+db.Dialect.Quote("migrations"))
		}
		reset()
		t.Cleanup(func() { reset(); db.Close() })
		if _, err := migrate.Up(ctx, db); err != nil {
			t.Fatal(err)
		}
		return db, ctx
	}
	sqldb, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { sqldb.Close() })
	db := database.Wrap("test", sqldb, mustDialect("sqlite"))
	if _, err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db, ctx
}

func mustDialect(n string) database.Dialect {
	d, _ := database.DialectFor(n)
	return d
}

func fill(t *testing.T, db *database.DB, ctx context.Context) {
	t.Helper()
	cats := database.For[Category](db)
	for _, n := range []string{"Minuman", "Makanan"} {
		c := Category{Name: n}
		if err := cats.Create(ctx, &c); err != nil {
			t.Fatal(err)
		}
	}
	_, err := database.For[Product](db).CreateMany(ctx, []Product{
		{SKU: "K1", Name: "Kopi", Price: 18000, CategoryID: 1},
		{SKU: "T1", Name: "Teh", Price: 12000, CategoryID: 1},
		{SKU: "N1", Name: "Nasi Goreng", Price: 28000, CategoryID: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.For[Tag](db).CreateMany(ctx, []Tag{{Name: "panas"}, {Name: "favorit"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO product_tags (product_id, tag_id) VALUES (1,1),(1,2),(2,2)"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.For[Review](db).CreateMany(ctx, []Review{{ProductID: 1, Body: "enak"}, {ProductID: 1, Body: "mantap"}}); err != nil {
		t.Fatal(err)
	}
}

func TestCreateFindWhere(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	q := database.For[Product](db)

	p, err := q.Find(ctx, 3)
	if err != nil || p.Name != "Nasi Goreng" || p.CreatedAt.IsZero() {
		t.Fatalf("find: %+v %v", p, err)
	}
	cheap, err := q.Where("price", "<", 20000).OrderBy("-price").Get(ctx)
	if err != nil || len(cheap) != 2 || cheap[0].Name != "Kopi" {
		t.Fatalf("where: %+v %v", cheap, err)
	}
	if n, _ := q.WhereIn("sku", "K1", "N1").Count(ctx); n != 2 {
		t.Errorf("whereIn count = %d", n)
	}
	if _, err := q.Find(ctx, 99); !database.IsNotFound(err) {
		t.Errorf("want not found, got %v", err)
	}
	if e, ok := errs.As(err404(q.Find(ctx, 99))); !ok || e.HTTPStatus() != 404 {
		t.Error("not found should be 404")
	}
}

func err404(_ Product, err error) error { return err }

func TestColumnNamesAreChecked(t *testing.T) {
	db, ctx := setup(t)
	_, err := database.For[Product](db).Where("name; DROP TABLE products", "x").Get(ctx)
	if e, ok := errs.As(err); !ok || e.Code != "ARV-DB-006" {
		t.Fatalf("want ARV-DB-006, got %v", err)
	}
	if _, err := database.For[Product](db).Where("price", "union", 1).Get(ctx); err == nil {
		t.Fatal("bad operator should fail")
	}
}

func TestEagerLoadingAvoidsN1(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	tctx := database.TrackQueries(ctx)
	ps, err := database.For[Product](db).With("Category", "Tags", "Reviews").OrderBy("id").Get(tctx)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, n := range database.QueryCounts(tctx) {
		total += n
	}
	if total != 5 { // products, categories, pivot, tags, reviews
		t.Errorf("want 5 queries, got %d: %v", total, database.QueryCounts(tctx))
	}
	if ps[0].Category == nil || ps[0].Category.Name != "Minuman" || ps[2].Category.Name != "Makanan" {
		t.Errorf("belongs_to: %+v", ps[0].Category)
	}
	if len(ps[0].Tags) != 2 || len(ps[1].Tags) != 1 || len(ps[2].Tags) != 0 {
		t.Errorf("many_to_many: %v %v %v", ps[0].Tags, ps[1].Tags, ps[2].Tags)
	}
	if len(ps[0].Reviews) != 2 {
		t.Errorf("has_many: %v", ps[0].Reviews)
	}
	cats, err := database.For[Category](db).With("Products").OrderBy("id").Get(ctx)
	if err != nil || len(cats[0].Products) != 2 || len(cats[1].Products) != 1 {
		t.Errorf("category products: %+v %v", cats, err)
	}
	if _, err := database.For[Product](db).With("Nope").Get(ctx); err == nil {
		t.Error("unknown relation should fail")
	}
}

func TestSoftDelete(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	q := database.For[Product](db)
	if n, err := q.Destroy(ctx, 1); err != nil || n != 1 {
		t.Fatalf("delete: %d %v", n, err)
	}
	if n, _ := q.Count(ctx); n != 2 {
		t.Errorf("deleted row should be hidden, count = %d", n)
	}
	if n, _ := q.WithTrashed().Count(ctx); n != 3 {
		t.Errorf("with trashed = %d", n)
	}
	gone, _ := q.OnlyTrashed().Get(ctx)
	if len(gone) != 1 || !gone[0].Trashed() {
		t.Errorf("only trashed: %+v", gone)
	}
	if n, _ := database.For[Review](db).Count(ctx); n != 0 {
		t.Errorf("cascade_soft should hide reviews, count = %d", n)
	}
	if n, err := q.Where("id", 1).Restore(ctx); err != nil || n != 1 {
		t.Fatalf("restore: %d %v", n, err)
	}
	if n, _ := database.For[Review](db).Count(ctx); n != 2 {
		t.Errorf("restore should bring reviews back, count = %d", n)
	}
	if _, err := database.For[Review](db).Where("product_id", 1).ForceDelete(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM product_tags"); err != nil {
		t.Fatal(err)
	}
	if n, err := q.Where("id", 1).ForceDelete(ctx); err != nil || n != 1 {
		t.Fatalf("force delete: %d %v", n, err)
	}
	if n, _ := q.WithTrashed().Count(ctx); n != 2 {
		t.Errorf("force delete should remove the row, count = %d", n)
	}
}

func TestBulkWrites(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	q := database.For[Product](db)

	rows := make([]Product, 1200) // 1200 rows x 8 columns > 999 params: needs batches
	for i := range rows {
		rows[i] = Product{SKU: fmt.Sprintf("B%04d", i), Name: "Barang", Price: int64(i), CategoryID: 2}
	}
	tctx := database.TrackQueries(ctx)
	n, err := q.CreateMany(tctx, rows)
	if err != nil || n != 1200 {
		t.Fatalf("create many: %d %v", n, err)
	}
	if c := sum(database.QueryCounts(tctx)); c < 1 || c > 20 {
		t.Errorf("want a few batched queries, got %d", c)
	}

	n, err = q.Where("category_id", 2).Where("price", "<", 100).Update(ctx, map[string]any{"name": "Murah"})
	if err != nil || n != 100 {
		t.Fatalf("mass update: %d %v", n, err)
	}
	up := []Product{{SKU: "K1", Name: "Kopi Baru", Price: 20000, CategoryID: 1}, {SKU: "X1", Name: "Baru", Price: 5000, CategoryID: 1}}
	if _, err := q.Upsert(ctx, up, []string{"sku"}, []string{"name", "price"}); err != nil {
		t.Fatal(err)
	}
	k, _ := q.Where("sku", "K1").First(ctx)
	if k.Name != "Kopi Baru" || k.Price != 20000 {
		t.Errorf("upsert update: %+v", k)
	}
	if ok, _ := q.Where("sku", "X1").Exists(ctx); !ok {
		t.Error("upsert insert missing")
	}

	seen := 0
	if err := q.Where("category_id", 2).Chunk(ctx, 250, func(b []Product) error { seen += len(b); return nil }); err != nil {
		t.Fatal(err)
	}
	if seen != 1201 {
		t.Errorf("chunk saw %d", seen)
	}
	page, err := q.OrderBy("id").Paginate(ctx, 2, 100)
	if err != nil || len(page.Items) != 100 || page.Total != 1204 || page.LastPage != 13 {
		t.Errorf("paginate: %d %d %d %v", len(page.Items), page.Total, page.LastPage, err)
	}
	items, next, err := q.CursorPaginate(ctx, 0, 10)
	if err != nil || len(items) != 10 || next != items[9].ID {
		t.Errorf("cursor: %d %d %v", len(items), next, err)
	}
	if n, _ := q.Where("price", ">=", 1000).Delete(ctx); n != 204 {
		t.Errorf("mass soft delete = %d", n)
	}
}

func TestBulkReport(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	rows := []Product{{SKU: "A", Name: "Ok", Price: 1, CategoryID: 1}, {SKU: "B", Name: "", Price: 1, CategoryID: 1}, {SKU: "C", Name: "Ok", Price: 1, CategoryID: 2}}
	check := func(i int, p Product) error {
		if strings.TrimSpace(p.Name) == "" {
			return errors.New("name is required")
		}
		return nil
	}
	rep, err := database.Bulk(ctx, db, rows, check, database.BulkOptions{})
	if err != nil || rep.Saved != 2 || len(rep.Failed) != 1 || rep.Failed[0].Index != 1 {
		t.Fatalf("bulk: %+v %v", rep, err)
	}
	rep, _ = database.Bulk(ctx, db, rows, check, database.BulkOptions{AllOrNothing: true})
	if rep.Saved != 0 {
		t.Errorf("all or nothing saved %d", rep.Saved)
	}
}

func TestTransactionRollsBack(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	err := db.Transaction(ctx, func(tx *database.DB) error {
		p := Product{SKU: "R1", Name: "Roti", CategoryID: 1}
		if err := database.For[Product](tx).Create(ctx, &p); err != nil {
			return err
		}
		return errors.New("stop")
	})
	if err == nil {
		t.Fatal("want error")
	}
	if ok, _ := database.For[Product](db).Where("sku", "R1").Exists(ctx); ok {
		t.Error("row should be rolled back")
	}
}

func TestSaveAndTimes(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	q := database.For[Product](db)
	p, _ := q.Find(ctx, 2)
	before := p.UpdatedAt
	time.Sleep(5 * time.Millisecond)
	p.Price = 13000
	if err := q.Save(ctx, &p); err != nil {
		t.Fatal(err)
	}
	p2, _ := q.Find(ctx, 2)
	if p2.Price != 13000 || !p2.UpdatedAt.After(before) || p2.UpdatedAt.Location() != time.UTC {
		t.Errorf("save: %+v", p2)
	}
}

func TestFactoryAndSeeder(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	f := seed.Factory(func(i int) Product {
		return Product{SKU: fmt.Sprintf("F%d", i), Name: fmt.Sprintf("Produk %d", i), Price: 1000}
	}).With(func(p *Product) { p.CategoryID = 2 })
	if _, err := f.Count(30).Create(ctx, db); err != nil {
		t.Fatal(err)
	}
	seed.Register("extra", func(ctx context.Context, db *database.DB) error {
		_, err := database.For[Tag](db).CreateMany(ctx, []Tag{{Name: "baru"}})
		return err
	})
	if err := seed.Run(ctx, db, "extra"); err != nil {
		t.Fatal(err)
	}
	if n, _ := database.For[Product](db).Where("category_id", 2).Count(ctx); n != 31 {
		t.Errorf("factory rows = %d", n)
	}
	if err := seed.Run(ctx, db, "nope"); err == nil {
		t.Error("unknown seeder should fail")
	}
}

func TestMigrateDown(t *testing.T) {
	db, ctx := setup(t)
	st, _ := migrate.StatusOf(ctx, db)
	if len(st) != 3 || st[0].Batch != 1 {
		t.Fatalf("status: %+v", st)
	}
	undone, err := migrate.Down(ctx, db, 1)
	if err != nil || len(undone) != 3 {
		t.Fatalf("down: %v %v", undone, err)
	}
	if _, err := database.For[Product](db).Count(ctx); err == nil {
		t.Error("products table should be gone")
	}
}

func TestPostgresPlaceholders(t *testing.T) {
	db := database.Wrap("pg", nil, mustDialect("postgres"))
	sql, args := database.For[Product](db).Where("name", "a?b").Where("price", ">", 5).OrderBy("id").Limit(10).ToSQL()
	want := `SELECT * FROM "products" WHERE ("name" = $1 AND "price" > $2) AND "deleted_at" IS NULL ORDER BY "id" ASC LIMIT 10`
	if sql != want || len(args) != 2 {
		t.Errorf("got  %s\nwant %s", sql, want)
	}
	ms := database.Wrap("ms", nil, mustDialect("sqlserver"))
	sql, _ = database.For[Tag](ms).Limit(5).Offset(10).ToSQL()
	if !strings.HasSuffix(sql, "ORDER BY (SELECT NULL) OFFSET 10 ROWS FETCH NEXT 5 ROWS ONLY") {
		t.Errorf("sqlserver: %s", sql)
	}
}

func sum(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

func TestOnChange(t *testing.T) {
	db, ctx := setup(t)
	fill(t, db, ctx)
	var got []string
	db.OnChange(func(_ context.Context, c database.Change) {
		got = append(got, fmt.Sprintf("%s %s %d %v", c.Table, c.Action, c.Count, c.IDs))
	})
	q := database.For[Product](db)
	p := Product{SKU: "C1", Name: "Cokelat", Price: 1, CategoryID: 1}
	if err := q.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	p.Price = 2
	if err := q.Save(ctx, &p); err != nil {
		t.Fatal(err)
	}
	q.Where("sku", "C1").Delete(ctx)
	database.For[Product](db).Where("sku", "C1").Restore(ctx)
	db.Transaction(ctx, func(tx *database.DB) error {
		database.For[Product](tx).Create(ctx, &Product{SKU: "C2", Name: "Batal", CategoryID: 1})
		return errors.New("rollback")
	})
	db.Transaction(ctx, func(tx *database.DB) error {
		_, err := database.For[Product](tx).Where("sku", "C1").Update(ctx, map[string]any{"price": 3})
		if len(got) != 4 {
			t.Errorf("change fired before commit: %v", got)
		}
		return err
	})
	want := []string{
		fmt.Sprintf("products created 1 [%d]", p.ID),
		fmt.Sprintf("products updated 1 [%d]", p.ID),
		"products deleted 1 []",
		"products restored 1 []",
		"products updated 1 []",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("changes:\n got %v\nwant %v", got, want)
	}
}
