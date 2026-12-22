package database_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/tenant"
)

// Seeds one invoice for tenant 1 and one for tenant 2.
func twoTenants(t *testing.T) (*database.DB, context.Context, context.Context, context.Context, Invoice, Invoice) {
	t.Helper()
	db, base := setup(t)
	a, b := tenant.With(base, "1"), tenant.With(base, "2")
	inv := database.For[Invoice](db)
	ia, ib := Invoice{Number: "A-1", Total: 100}, Invoice{Number: "B-1", Total: 200}
	if err := inv.Create(a, &ia); err != nil {
		t.Fatal(err)
	}
	if err := inv.Create(b, &ib); err != nil {
		t.Fatal(err)
	}
	return db, base, a, b, ia, ib
}

func TestTenantScopeInsideTransaction(t *testing.T) {
	db, _, a, b, ia, _ := twoTenants(t)
	err := db.Transaction(b, func(tx *database.DB) error {
		inv := database.For[Invoice](tx)
		if _, err := inv.Find(b, ia.ID); !database.IsNotFound(err) {
			t.Errorf("tenant 2 read tenant 1's invoice inside a transaction: %v", err)
		}
		if n, err := inv.Where("id", ia.ID).Update(b, map[string]any{"total": 0}); err != nil || n != 0 {
			t.Errorf("tenant 2 updated tenant 1 inside a transaction: %d %v", n, err)
		}
		if n, err := inv.Where("id", ia.ID).ForceDelete(b); err != nil || n != 0 {
			t.Errorf("tenant 2 deleted tenant 1 inside a transaction: %d %v", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := database.For[Invoice](db).Find(a, ia.ID); err != nil || got.Total != 100 {
		t.Fatalf("tenant 1's invoice changed: %+v %v", got, err)
	}
}

func TestWhereRawCannotEscapeTheTenantScope(t *testing.T) {
	db, _, _, b, ia, _ := twoTenants(t)
	inv := database.For[Invoice](db)
	// A raw OR stays inside the parentheses that are ANDed with the tenant.
	if rows, err := inv.WhereRaw("1 = 1 OR id = ?", ia.ID).Get(b); err != nil || len(rows) != 1 || rows[0].TenantID != 2 {
		t.Fatalf("raw OR reached another tenant: %+v %v", rows, err)
	}
	// Closing the builder's parentheses or cutting the rest off is refused.
	for _, cond := range []string{
		"1 = 1)) OR ((1 = 1",
		"1 = 1) OR (1 = 1",
		"1 = 1 --",
		"1 = 1 /* x */",
		"1 = 1; DELETE FROM invoices",
		"name = 'open",
		"(1 = 1",
	} {
		rows, err := inv.WhereRaw(cond).Get(b)
		if code(err) != "ARV-DB-020" {
			t.Errorf("%q: got %d rows, err %v; want ARV-DB-020", cond, len(rows), err)
		}
	}
	// Quotes and brackets that only hold text are fine.
	for _, cond := range []string{"number <> 'a)--b'", "number <> 'it''s'", "(total > ? AND total < ?)"} {
		args := []any{}
		if cond[0] == '(' {
			args = []any{0, 1000}
		}
		if _, err := inv.WhereRaw(cond, args...).Get(b); err != nil {
			t.Errorf("%q: %v", cond, err)
		}
	}
}

func TestTenantCannotWriteOtherTenantInBulk(t *testing.T) {
	db, _, a, b, _, _ := twoTenants(t)
	inv := database.For[Invoice](db)
	rows := []Invoice{{Number: "B-2"}, {Number: "B-3", BelongsToTenant: database.BelongsToTenant{TenantID: 1}}}
	if _, err := inv.CreateMany(b, rows); code(err) != "ARV-DB-018" {
		t.Fatalf("CreateMany with a row for another tenant: %v", err)
	}
	if n, _ := inv.Count(a); n != 1 {
		t.Fatalf("tenant 1 got a row from tenant 2's bulk insert: %d", n)
	}
	rep, err := database.Bulk(b, db, []Invoice{{Number: "B-4"}}, nil, database.BulkOptions{})
	if err != nil || rep.Saved != 1 {
		t.Fatalf("bulk for tenant 2: %+v %v", rep, err)
	}
	if n, _ := inv.Count(b); n != 2 {
		t.Fatalf("tenant 2 count after bulk = %d", n)
	}
}

func TestRestoreAndChunkStayInsideTheTenant(t *testing.T) {
	db, _, a, b, ia, _ := twoTenants(t)
	inv := database.For[Invoice](db)
	if _, err := inv.Where("id", ia.ID).Delete(a); err != nil {
		t.Fatal(err)
	}
	if n, err := inv.Where("id", ia.ID).Restore(b); err != nil || n != 0 {
		t.Fatalf("tenant 2 restored tenant 1's invoice: %d %v", n, err)
	}
	if n, _ := inv.OnlyTrashed().Count(a); n != 1 {
		t.Fatal("tenant 1's invoice should still be deleted")
	}
	var seen []int64
	err := inv.Chunk(b, 1, func(rows []Invoice) error {
		for _, r := range rows {
			seen = append(seen, r.TenantID)
		}
		return nil
	})
	if err != nil || len(seen) != 1 || seen[0] != 2 {
		t.Fatalf("chunk for tenant 2 saw tenants %v (%v)", seen, err)
	}
}

func TestCrossTenantQueriesAreAudited(t *testing.T) {
	db, base, a, _, _, _ := twoTenants(t)
	var mu sync.Mutex
	var got []database.CrossTenant
	db.OnCrossTenant(func(_ context.Context, c database.CrossTenant) {
		mu.Lock()
		got = append(got, c)
		mu.Unlock()
	})
	inv := database.For[Invoice](db)
	if n, err := inv.WithoutTenant("laporan bulanan").Count(base); err != nil || n != 2 {
		t.Fatalf("cross-tenant count: %d %v", n, err)
	}
	if _, err := inv.WithoutTenant("hapus").Where("number", "nope").Delete(a); err != nil {
		t.Fatal(err)
	}
	// A scoped query leaves no trail.
	if _, err := inv.Count(a); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 audit entries (one per call), got %+v", got)
	}
	if got[0] != (database.CrossTenant{Table: "invoices", Action: "count", Reason: "laporan bulanan"}) {
		t.Fatalf("first entry: %+v", got[0])
	}
	if got[1].Action != "delete" || got[1].Tenant != "1" || got[1].Reason != "hapus" {
		t.Fatalf("second entry: %+v", got[1])
	}
}

func TestPruneWorksForTenantModels(t *testing.T) {
	db, _, a, b, ia, ib := twoTenants(t)
	inv := database.For[Invoice](db)
	old := time.Now().UTC().AddDate(0, 0, -40)
	for ctx, id := range map[context.Context]int64{a: ia.ID, b: ib.ID} {
		if _, err := inv.Where("id", id).Delete(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := inv.OnlyTrashed().Where("id", id).Update(ctx, map[string]any{"deleted_at": old}); err != nil {
			t.Fatal(err)
		}
	}
	database.Prunable[Invoice](30)
	got, err := database.Prune(context.Background(), db)
	if err != nil {
		t.Fatalf("prune with a tenant model failed (it has no tenant): %v", err)
	}
	if got["invoices"] != 2 {
		t.Fatalf("pruned %v, want 2 invoices", got)
	}
}
