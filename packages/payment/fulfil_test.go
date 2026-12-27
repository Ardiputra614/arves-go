package payment

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sync"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
)

type shopOrder struct {
	ID     int64  `db:"id"`
	Number string `db:"number"`
	Total  int64  `db:"total"`
	Status string `db:"status"`
}

func (shopOrder) TableName() string { return "orders" }

func TestFulfilDeliversOncePaidInFull(t *testing.T) {
	sqldb, err := sql.Open("sqlite", "file:fulfil?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { sqldb.Close() })
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("main", sqldb, d)
	if err := (&migrate.Schema{DB: db, Ctx: ctx}).Create("orders", func(t *migrate.Table) {
		t.ID()
		t.String("number")
		t.BigInteger("total")
		t.String("status")
	}); err != nil {
		t.Fatal(err)
	}
	if err := database.For[shopOrder](db).Create(ctx, &shopOrder{Number: "INV-1", Total: 1000, Status: "waiting"}); err != nil {
		t.Fatal(err)
	}
	delivered, fail := 0, true
	update := Fulfil(db,
		func(ctx context.Context, tx *database.DB, n string) (int64, error) {
			o, err := database.For[shopOrder](tx).Where("number", n).First(ctx)
			return o.Total, err
		},
		func(ctx context.Context, tx *database.DB, n string) (int64, error) {
			return database.For[shopOrder](tx).Where("number", n).Where("status", "waiting").Update(ctx, map[string]any{"status": "paid"})
		},
		func(context.Context, *database.DB, Status) error {
			if fail {
				fail = false
				return errors.New("supplier is down")
			}
			delivered++
			return nil
		})
	status := func(state State, amount int64, order string) Status {
		return Status{Ref: Ref{OrderID: order}, State: state, Amount: amount}
	}
	for _, s := range []Status{
		status(Pending, 1000, "INV-1"), status(Expired, 1000, "INV-1"), status(Refunded, 1000, "INV-1"), status(Failed, 1000, "INV-1"),
		status(Paid, 999, "INV-1"), status(Paid, 0, "INV-1"), status(Paid, 1000, "INV-404"),
	} {
		if err := update(ctx, s); err != nil || delivered != 0 || !fail {
			t.Fatalf("%+v: %v", s, err)
		}
	}
	if err := update(ctx, status(Paid, 1000, "INV-1")); err == nil {
		t.Fatal("a failed delivery must answer with an error, so the gateway tries again")
	}
	if o, _ := database.For[shopOrder](db).First(ctx); o.Status != "waiting" {
		t.Fatalf("the claim must be undone, status %q", o.Status)
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := update(ctx, status(Paid, 1000, "INV-1")); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if delivered != 1 {
		t.Fatalf("delivered %d times", delivered)
	}
}

func TestGatewayKeysStayOnTheirHost(t *testing.T) {
	other := newFake(t)
	f := newFake(t)
	f.Config.Handler = http.RedirectHandler(other.URL, http.StatusTemporaryRedirect)
	g := &Tripay{APIKey: "DEV-k", PrivateKey: "p", MerchantCode: "T1", BaseURL: f.URL}
	if _, err := g.Status(ctx, Ref{ID: "R1"}); err == nil || len(other.calls) != 0 {
		t.Fatalf("redirect to another host followed: %v %v", err, other.calls)
	}
}
