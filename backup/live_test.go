package backup

import (
	"compress/gzip"
	"context"
	"os"
	"os/exec"
	"testing"

	"github.com/Ardiputra614/arves-go/database"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// TestDumpAndRestoreLive backs up a real PostgreSQL, MySQL or MariaDB server
// with pg_dump/mysqldump, changes the data, restores, and checks the data is
// back. It runs only with ARVES_TEST_DB and ARVES_TEST_DSN set and the tools
// installed (CI does this).
func TestDumpAndRestoreLive(t *testing.T) {
	kind, dsn := os.Getenv("ARVES_TEST_DB"), os.Getenv("ARVES_TEST_DSN")
	tools := map[string][2]string{"postgres": {"pg_dump", "pg_restore"}, "mysql": {"mysqldump", "mysql"}, "mariadb": {"mysqldump", "mysql"}}
	need, ok := tools[kind]
	if !ok {
		t.Skip("ARVES_TEST_DB is not postgres, mysql or mariadb")
	}
	for _, tool := range need {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	ctx := context.Background()
	db, err := database.Open("backup-test", database.Config{Connection: kind, DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q := db.Dialect.Quote
	db.Exec(ctx, "DROP TABLE IF EXISTS "+q("backup_live"))
	t.Cleanup(func() { db.Exec(context.Background(), "DROP TABLE IF EXISTS "+q("backup_live")) })
	if _, err := db.Exec(ctx, "CREATE TABLE "+q("backup_live")+" (id INT PRIMARY KEY, name VARCHAR(50))"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO "+q("backup_live")+" (id, name) VALUES (1, 'asli'), (2, 'kedua')"); err != nil {
		t.Fatal(err)
	}
	file, err := Run(ctx, db, Options{Dir: t.TempDir(), DSN: dsn})
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	if err := Verify(file); err != nil {
		t.Fatalf("verify: %v", err)
	}
	db.Exec(ctx, "UPDATE "+q("backup_live")+" SET name = 'rusak'")
	db.Exec(ctx, "DELETE FROM "+q("backup_live")+" WHERE id = 2")
	if err := Restore(ctx, db, file, "", Options{DSN: dsn}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	rows, err := db.Query(ctx, "SELECT name FROM "+q("backup_live")+" ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var n string
		rows.Scan(&n)
		got = append(got, n)
	}
	if len(got) != 2 || got[0] != "asli" || got[1] != "kedua" {
		t.Fatalf("after restore: %v", got)
	}

	if kind != "postgres" {
		return
	}
	// The path used when pg_restore is newer than the server: through SQL
	// text and psql, in one transaction.
	db.Exec(ctx, "UPDATE "+q("backup_live")+" SET name = 'rusak lagi'")
	f, _ := os.Open(file)
	defer f.Close()
	zr, _ := gzip.NewReader(f)
	if err := restorePGFromSQL(ctx, zr, dsn); err != nil {
		t.Fatalf("restore through SQL: %v", err)
	}
	var name string
	r2, _ := db.Query(ctx, "SELECT name FROM "+q("backup_live")+" WHERE id = 1")
	defer r2.Close()
	if !r2.Next() || r2.Scan(&name) != nil || name != "asli" {
		t.Fatalf("after restore through SQL: %q", name)
	}
}

func TestMajorVersion(t *testing.T) {
	for in, want := range map[string]int{
		"pg_restore (PostgreSQL) 18.7 (Ubuntu 18.7-1.pgdg26.04+5)": 18,
		"pg_restore (PostgreSQL) 16.15":                            16,
		"rusak":                                                    0,
	} {
		if got := majorVersion(in); got != want {
			t.Errorf("%q: %d", in, got)
		}
	}
}
