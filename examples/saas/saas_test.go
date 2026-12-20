package main

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/tenant"
)

func TestSaasExample(t *testing.T) {
	sqldb, err := sql.Open("sqlite", "file:saas?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	sqldb.SetMaxOpenConns(1)
	defer sqldb.Close()
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("main", sqldb, d)
	ctx := context.Background()
	if _, err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	cfg := config.App{Name: "saas", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "en", Timezone: "UTC", API: true}
	app, err := foundation.New(cfg, foundation.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	Routes(app, db, nil)

	database.For[Member](db).Create(ctx, &Member{UserID: 1, TenantID: 1})
	database.For[Member](db).Create(ctx, &Member{UserID: 2, TenantID: 2})
	database.For[Product](db).Create(tenant.With(ctx, "2"), &Product{Name: "milik tenant 2", Price: 5})
	writer, _ := auth.IssueTokenWith(ctx, db, 1, auth.TokenOptions{Name: "admin", Scopes: []string{"products:*"}, Tenant: "1", TTL: time.Hour})
	reader, _ := auth.IssueTokenWith(ctx, db, 1, auth.TokenOptions{Name: "kasir", Scopes: []string{"products:read"}})

	call := func(method, path, token, tenantID, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Tenant", tenantID)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json")
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w
	}
	if w := call("POST", "/api/products/", writer, "1", `{"name":"kopi","price":15000,"tenant_id":2}`); w.Code != 201 || !strings.Contains(w.Body.String(), `"tenant_id":1`) {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	if w := call("GET", "/api/products/", reader, "1", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "kopi") || strings.Contains(w.Body.String(), "milik tenant 2") {
		t.Fatalf("list for tenant 1: %d %s", w.Code, w.Body.String())
	}
	if w := call("POST", "/api/products/", reader, "1", `{"name":"x"}`); w.Code != 403 {
		t.Fatalf("a read token wrote: %d", w.Code)
	}
	if w := call("GET", "/api/products/", reader, "2", ""); w.Code != 403 {
		t.Fatalf("user 1 reached tenant 2 by changing the header: %d", w.Code)
	}
	if err := LockAccount(ctx, db, 1); err != nil {
		t.Fatal(err)
	}
	if w := call("GET", "/api/products/", reader, "1", ""); w.Code != 401 {
		t.Fatalf("token still works after LockAccount: %d", w.Code)
	}
}
