package database_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/tenant"
)

type benchItem struct {
	database.Model
	Name  string `db:"name"`
	Price int    `db:"price"`
}

func (benchItem) TableName() string { return "bench_items" }

func benchDB(b *testing.B) (*database.DB, context.Context) {
	b.Helper()
	sqldb, err := sql.Open("sqlite", "file:"+b.Name()+"?mode=memory&cache=shared")
	if err != nil {
		b.Fatal(err)
	}
	sqldb.SetMaxOpenConns(1)
	b.Cleanup(func() { sqldb.Close() })
	db := database.Wrap("bench", sqldb, mustDialect("sqlite"))
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE bench_items (id INTEGER PRIMARY KEY, name TEXT, price INTEGER, created_at DATETIME, updated_at DATETIME)`); err != nil {
		b.Fatal(err)
	}
	rows := make([]benchItem, 1000)
	for i := range rows {
		rows[i] = benchItem{Name: fmt.Sprintf("barang %d", i), Price: i}
	}
	if _, err := database.For[benchItem](db).CreateMany(ctx, rows); err != nil {
		b.Fatal(err)
	}
	return db, ctx
}

// One page of 20 rows with a filter and an order, read into structs.
// Run with: go test -run '^$' -bench . -benchmem ./database
func BenchmarkQueryPage(b *testing.B) {
	db, ctx := benchDB(b)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := database.For[benchItem](db).Where("price", ">", 100).OrderBy("price", "desc").Limit(20).Get(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFirstByID(b *testing.B) {
	db, ctx := benchDB(b)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := database.For[benchItem](db).Where("id", 500).First(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

type benchTenantItem struct {
	database.Model
	database.BelongsToTenant
	Name  string `db:"name"`
	Price int    `db:"price"`
}

func (benchTenantItem) TableName() string { return "bench_tenant_items" }

// The same page as BenchmarkQueryPage on a BelongsToTenant model, to show
// what tenant scoping adds.
func BenchmarkTenantQueryPage(b *testing.B) {
	db, ctx := benchDB(b)
	if _, err := db.Exec(ctx, `CREATE TABLE bench_tenant_items (id INTEGER PRIMARY KEY, tenant_id INTEGER, name TEXT, price INTEGER, created_at DATETIME, updated_at DATETIME)`); err != nil {
		b.Fatal(err)
	}
	tctx := tenant.With(ctx, "1")
	rows := make([]benchTenantItem, 1000)
	for i := range rows {
		rows[i] = benchTenantItem{Name: fmt.Sprintf("barang %d", i), Price: i}
	}
	if _, err := database.For[benchTenantItem](db).CreateMany(tctx, rows); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := database.For[benchTenantItem](db).Where("price", ">", 100).OrderBy("price", "desc").Limit(20).Get(tctx); err != nil {
			b.Fatal(err)
		}
	}
}
