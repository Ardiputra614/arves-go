package database_test

import (
	"context"
	"sync"
	"testing"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/tenant"
)

type Invoice struct {
	database.Model
	database.BelongsToTenant
	database.SoftDeletes
	Number string    `db:"number"`
	Total  int64     `db:"total"`
	Lines  []InvLine `rel:"has_many,fk=invoice_id,cascade_soft"`
}

type InvLine struct {
	database.Model
	database.BelongsToTenant
	database.SoftDeletes
	InvoiceID int64  `db:"invoice_id"`
	Item      string `db:"item"`
}

func (InvLine) TableName() string { return "inv_lines" }

type Note struct {
	database.Model
	database.BelongsToTenantKey
	Body string `db:"body"`
}

func init() {
	migrate.Register("2026_01_02_000001_create_tenant_tables",
		func(s *migrate.Schema) error {
			if err := s.Create("invoices", func(t *migrate.Table) {
				t.ID()
				t.TenantID()
				t.String("number", 40)
				t.BigInteger("total")
				t.Timestamps()
				t.SoftDeletes()
				t.Unique("tenant_id", "number")
			}); err != nil {
				return err
			}
			if err := s.Create("inv_lines", func(t *migrate.Table) {
				t.ID()
				t.TenantID()
				t.BigInteger("invoice_id")
				t.String("item", 40)
				t.Timestamps()
				t.SoftDeletes()
			}); err != nil {
				return err
			}
			return s.Create("notes", func(t *migrate.Table) {
				t.ID()
				t.TenantKey()
				t.Text("body")
				t.Timestamps()
			})
		},
		func(s *migrate.Schema) error {
			for _, t := range []string{"notes", "inv_lines", "invoices"} {
				if err := s.DropIfExists(t); err != nil {
					return err
				}
			}
			return nil
		})
}

func code(err error) string {
	if e, ok := errs.As(err); ok {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestTenantIsolation(t *testing.T) {
	db, base := setup(t)
	a, b := tenant.With(base, "1"), tenant.With(base, "2")
	inv := database.For[Invoice](db)
	lines := database.For[InvLine](db)

	// No tenant in the context: every read and write fails instead of
	// reaching all tenants.
	if _, err := inv.Get(base); code(err) != "ARV-DB-017" {
		t.Fatalf("Get without tenant: %v", err)
	}
	if _, err := inv.Count(base); code(err) != "ARV-DB-017" {
		t.Fatalf("Count without tenant: %v", err)
	}
	if err := inv.Create(base, &Invoice{Number: "X"}); code(err) != "ARV-DB-017" {
		t.Fatalf("Create without tenant: %v", err)
	}
	if _, err := inv.Where("id", 1).Update(base, map[string]any{"total": 1}); code(err) != "ARV-DB-017" {
		t.Fatalf("Update without tenant: %v", err)
	}
	if _, err := inv.Where("id", 1).Delete(base); code(err) != "ARV-DB-017" {
		t.Fatalf("Delete without tenant: %v", err)
	}
	if _, err := inv.Get(tenant.With(base, "abc")); code(err) != "ARV-DB-017" {
		t.Fatalf("a text tenant id cannot match a numeric tenant column: %v", err)
	}

	ia := Invoice{Number: "A-1", Total: 100}
	if err := inv.Create(a, &ia); err != nil || ia.TenantID != 1 {
		t.Fatalf("create for tenant 1: %+v %v", ia, err)
	}
	if err := lines.Create(a, &InvLine{InvoiceID: ia.ID, Item: "kopi"}); err != nil {
		t.Fatal(err)
	}
	ib := Invoice{Number: "B-1", Total: 200}
	if err := inv.Create(b, &ib); err != nil || ib.TenantID != 2 {
		t.Fatalf("create for tenant 2: %+v %v", ib, err)
	}

	// Reads see only their own rows, OrWhere included.
	if rows, err := inv.Get(b); err != nil || len(rows) != 1 || rows[0].Number != "B-1" {
		t.Fatalf("tenant 2 reads: %+v %v", rows, err)
	}
	if _, err := inv.Find(b, ia.ID); !database.IsNotFound(err) {
		t.Fatalf("tenant 2 must not find tenant 1's invoice: %v", err)
	}
	if rows, _ := inv.Where("number", "nope").OrWhere("id", ia.ID).Get(b); len(rows) != 0 {
		t.Fatalf("OrWhere leaked another tenant's row: %+v", rows)
	}
	if n, _ := inv.Count(b); n != 1 {
		t.Fatalf("count for tenant 2 = %d", n)
	}
	if p, _ := inv.Paginate(b, 1, 10); p.Total != 1 || len(p.Items) != 1 {
		t.Fatalf("paginate for tenant 2: %+v", p)
	}

	// Writes cannot reach another tenant.
	if n, err := inv.Where("id", ia.ID).Update(b, map[string]any{"total": 0}); err != nil || n != 0 {
		t.Fatalf("tenant 2 updated tenant 1's invoice: %d %v", n, err)
	}
	if n, err := inv.UpdateMany(b, map[int64]map[string]any{ia.ID: {"total": int64(0)}}); err != nil || n != 0 {
		t.Fatalf("tenant 2 bulk updated tenant 1's invoice: %d %v", n, err)
	}
	if _, err := inv.UpdateMany(b, map[int64]map[string]any{ib.ID: {"tenant_id": int64(1)}}); code(err) != "ARV-DB-018" {
		t.Fatalf("bulk moving a row to another tenant must fail: %v", err)
	}
	if _, err := inv.UpdateMany(base, map[int64]map[string]any{ia.ID: {"total": int64(0)}}); code(err) != "ARV-DB-017" {
		t.Fatalf("UpdateMany without tenant: %v", err)
	}
	if n, err := inv.Where("id", ia.ID).Delete(b); err != nil || n != 0 {
		t.Fatalf("tenant 2 deleted tenant 1's invoice: %d %v", n, err)
	}
	if n, err := inv.Where("id", ia.ID).ForceDelete(b); err != nil || n != 0 {
		t.Fatalf("tenant 2 force deleted tenant 1's invoice: %d %v", n, err)
	}
	if _, err := inv.Where("id", ib.ID).Update(b, map[string]any{"tenant_id": 1}); code(err) != "ARV-DB-018" {
		t.Fatalf("moving a row to another tenant must fail: %v", err)
	}
	if err := inv.Create(b, &Invoice{Number: "B-2", BelongsToTenant: database.BelongsToTenant{TenantID: 1}}); code(err) != "ARV-DB-018" {
		t.Fatalf("creating a row for another tenant must fail: %v", err)
	}
	stolen := ia
	stolen.Total = 0
	if err := inv.Save(b, &stolen); code(err) != "ARV-DB-018" {
		t.Fatalf("saving another tenant's row must fail: %v", err)
	}
	forged := ia
	forged.TenantID, forged.Total = 2, 0
	if err := inv.Save(b, &forged); err != nil {
		t.Fatal(err)
	}
	if got, _ := inv.Find(a, ia.ID); got.Total != 100 || got.TenantID != 1 {
		t.Fatalf("a forged Save changed tenant 1's invoice: %+v", got)
	}
	if _, err := inv.Upsert(b, []Invoice{{Number: "A-1", Total: 9}}, []string{"number"}, []string{"total"}); code(err) != "ARV-DB-019" {
		t.Fatalf("upsert without tenant_id in the key must fail: %v", err)
	}
	if _, err := inv.Upsert(b, []Invoice{{Number: "A-1", Total: 9}}, []string{"tenant_id", "number"}, []string{"total"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := inv.Find(a, ia.ID); got.Total != 100 {
		t.Fatalf("tenant 2's upsert overwrote tenant 1: %+v", got)
	}

	// Eager loading stays inside the tenant, even if a foreign key points across.
	if err := lines.WithoutTenant().Create(base, &InvLine{BelongsToTenant: database.BelongsToTenant{TenantID: 2}, InvoiceID: ia.ID, Item: "sisipan"}); err != nil {
		t.Fatal(err)
	}
	got, err := inv.With("Lines").Find(a, ia.ID)
	if err != nil || len(got.Lines) != 1 || got.Lines[0].Item != "kopi" {
		t.Fatalf("eager load for tenant 1: %+v %v", got.Lines, err)
	}

	// Soft deleting cascades only inside the tenant.
	if n, err := inv.Where("id", ia.ID).Delete(a); err != nil || n != 1 {
		t.Fatalf("delete own invoice: %d %v", n, err)
	}
	if n, _ := lines.Count(b); n != 1 {
		t.Fatalf("tenant 2's line was touched by tenant 1's cascade: %d left", n)
	}

	// WithoutTenant is the explicit way to see everything.
	if n, _ := inv.WithoutTenant().WithTrashed().Count(base); n != 3 {
		t.Fatalf("WithoutTenant count = %d, want 3", n)
	}
}

func TestTenantKeyAndConcurrency(t *testing.T) {
	db, base := setup(t)
	notes := database.For[Note](db)
	for _, id := range []string{"acme", "globex"} {
		for range 3 {
			if err := notes.Create(tenant.With(base, id), &Note{Body: id}); err != nil {
				t.Fatal(err)
			}
		}
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := []string{"acme", "globex"}[i%2]
			rows, err := notes.Get(tenant.With(context.Background(), id))
			if err != nil || len(rows) != 3 {
				t.Errorf("%s: %d rows %v", id, len(rows), err)
			}
			for _, r := range rows {
				if r.Body != id || r.TenantID != id {
					t.Errorf("%s saw %+v", id, r)
				}
			}
		}()
	}
	wg.Wait()
}
