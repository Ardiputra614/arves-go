package database_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/database/migrate"
)

func TestHasTable(t *testing.T) {
	db, ctx := setup(t)
	s := &migrate.Schema{DB: db, Ctx: ctx}
	if ok, err := s.HasTable("has_table_demo"); err != nil || ok {
		t.Fatalf("missing table: %v %v", ok, err)
	}
	if err := s.Create("has_table_demo", func(tb *migrate.Table) { tb.ID() }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.DropIfExists("has_table_demo") })
	if ok, err := s.HasTable("has_table_demo"); err != nil || !ok {
		t.Fatalf("created table: %v %v", ok, err)
	}
}

// Old rows written in WIB move to UTC once, and only the columns that should.
func TestConvertToUTC(t *testing.T) {
	db, ctx := setup(t)
	wib, err := migrate.ParseOffset("+07:00")
	if err != nil || wib != 7*time.Hour {
		t.Fatalf("offset: %v %v", wib, err)
	}
	for _, bad := range []string{"", "7", "+00:00", "+20:00"} {
		if _, err := migrate.ParseOffset(bad); err == nil {
			t.Errorf("offset %q accepted", bad)
		}
	}
	name := db.Dialect.Name()
	if name == "sqlite" {
		if _, err := migrate.ConvertToUTC(ctx, db, migrate.UTCOptions{Offset: wib}); err == nil {
			t.Fatal("sqlite must be refused")
		}
		return
	}

	var ddl []string
	switch name {
	case "postgres":
		ddl = []string{
			`CREATE TABLE legacy_orders (id INT PRIMARY KEY, created_at TIMESTAMP, updated_at TIMESTAMP, kept_at TIMESTAMP, zoned_at TIMESTAMPTZ)`,
			// An old system often sets updated_at with a trigger.
			`CREATE OR REPLACE FUNCTION legacy_touch() RETURNS trigger AS $$ BEGIN NEW.updated_at = now(); RETURN NEW; END $$ LANGUAGE plpgsql`,
			`CREATE TRIGGER legacy_touch BEFORE UPDATE ON legacy_orders FOR EACH ROW EXECUTE FUNCTION legacy_touch()`,
		}
	case "sqlserver":
		ddl = []string{`CREATE TABLE legacy_orders (id INT PRIMARY KEY, created_at DATETIME2, updated_at DATETIME, kept_at DATETIME2, zoned_at DATETIMEOFFSET)`}
	default:
		ddl = []string{`CREATE TABLE legacy_orders (id INT PRIMARY KEY, created_at DATETIME NULL,
			updated_at TIMESTAMP NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP, kept_at DATETIME NULL, zoned_at DATETIME NULL)`}
	}
	drop := func() {
		db.Exec(ctx, "DROP TABLE IF EXISTS legacy_orders")
		db.Exec(ctx, "DROP TABLE IF EXISTS arves_flags")
	}
	drop()
	t.Cleanup(drop)
	for _, q := range ddl {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	local := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC) // 03:00 WIB, the day before in UTC
	utc := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	ins := "INSERT INTO legacy_orders (id, created_at, updated_at, kept_at, zoned_at) VALUES (?, ?, ?, ?, ?)"
	if name == "postgres" {
		ins = "INSERT INTO legacy_orders (id, created_at, updated_at, kept_at, zoned_at) VALUES ($1, $2, $3, $4, $5)"
	}
	if name == "sqlserver" {
		ins = "INSERT INTO legacy_orders (id, created_at, updated_at, kept_at, zoned_at) VALUES (@p1, @p2, @p3, @p4, @p5)"
	}
	if _, err := db.Exec(ctx, ins, 1, local, local, local, local); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, ins, 2, nil, local, nil, nil); err != nil {
		t.Fatal(err)
	}
	read := func(col string, id int) time.Time {
		t.Helper()
		var v *time.Time
		rows, err := db.Query(ctx, "SELECT "+col+" FROM legacy_orders WHERE id = "+string(rune('0'+id)))
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		if !rows.Next() {
			t.Fatal("no row")
		}
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		if v == nil {
			return time.Time{}
		}
		return v.UTC()
	}
	before := map[string]time.Time{}
	for _, c := range []string{"created_at", "updated_at", "kept_at", "zoned_at"} {
		before[c] = read(c, 1)
	}

	o := migrate.UTCOptions{Offset: wib, Skip: []string{"legacy_orders.kept_at"}}
	if name == "mysql" || name == "mariadb" {
		o.Skip = append(o.Skip, "legacy_orders.zoned_at") // no zoned type there
	}
	if _, err := migrate.ConvertToUTC(ctx, db, migrate.UTCOptions{Offset: wib, Skip: []string{"legacy_order"}}); err == nil {
		t.Fatal("a mistyped --skip must stop the run")
	}
	report, err := migrate.ConvertToUTC(ctx, db, o)
	if err != nil {
		t.Fatal(err)
	}
	var row *migrate.UTCTable
	for i := range report {
		if report[i].Name == "legacy_orders" {
			row = &report[i]
		}
	}
	if row == nil || row.Rows != 2 || strings.Join(row.Columns, ",") != "created_at,updated_at" ||
		!strings.HasPrefix(row.After, "2026-01-01") || !strings.HasPrefix(row.Before, "2026-01-02") {
		t.Fatalf("preview: %+v", row)
	}
	if got := read("created_at", 1); !got.Equal(before["created_at"]) {
		t.Fatalf("a preview changed data: %v", got)
	}

	o.Apply = true
	if _, err := migrate.ConvertToUTC(ctx, db, o); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"created_at", "updated_at"} {
		if got := read(c, 1); !got.Equal(utc) {
			t.Errorf("%s = %v, want %v", c, got, utc)
		}
	}
	for _, c := range []string{"kept_at", "zoned_at"} {
		if got := read(c, 1); !got.Equal(before[c]) {
			t.Errorf("%s moved: %v, was %v", c, got, before[c])
		}
	}
	if got := read("created_at", 2); !got.IsZero() {
		t.Errorf("NULL became %v", got)
	}
	if got := read("updated_at", 2); !got.Equal(utc) {
		t.Errorf("row 2 updated_at = %v, want %v", got, utc)
	}

	if _, err := migrate.ConvertToUTC(ctx, db, o); err == nil || !strings.Contains(err.Error(), "ARV-MIG-005") {
		t.Fatalf("second run: %v", err)
	}
	if got := read("created_at", 1); !got.Equal(utc) {
		t.Errorf("second run moved the data again: %v", got)
	}
}
