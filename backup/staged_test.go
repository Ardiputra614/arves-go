package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Ardiputra614/arves-go/database"

	_ "modernc.org/sqlite"
)

func mysqlLive(t *testing.T) (*database.DB, string) {
	t.Helper()
	kind, dsn := os.Getenv("ARVES_TEST_DB"), os.Getenv("ARVES_TEST_DSN")
	if kind != "mysql" && kind != "mariadb" {
		t.Skip("ARVES_TEST_DB is not mysql or mariadb")
	}
	for _, tool := range []string{"mysqldump", "mysql"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	db, err := database.Open("staged-test", database.Config{Connection: kind, DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, dsn
}

func names(t *testing.T, db *database.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(context.Background(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func gzFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	f, _ := os.Create(p)
	zw := gzip.NewWriter(f)
	zw.Write([]byte(body))
	zw.Close()
	f.Close()
	return p
}

// A staged MySQL restore: foreign keys survive, the old tables are kept
// aside, and a dump that fails half way leaves the live data untouched.
func TestStagedMySQLRestore(t *testing.T) {
	db, dsn := mysqlLive(t)
	ctx := context.Background()
	q := db.Dialect.Quote
	args, _ := mysqlArgs(dsn)
	live := args[len(args)-1]
	cleanup := func() {
		for _, s := range names(t, db, "SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME LIKE ?", live+"\\_rs\\_%") {
			db.Exec(ctx, "DROP DATABASE "+q(s))
		}
		for _, s := range names(t, db, "SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME LIKE ?", live+"\\_old\\_%") {
			db.Exec(ctx, "DROP DATABASE "+q(s))
		}
		db.Exec(ctx, "DROP VIEW IF EXISTS "+q("staged_view"))
		db.Exec(ctx, "DROP TABLE IF EXISTS "+q("staged_child"))
		db.Exec(ctx, "DROP TABLE IF EXISTS "+q("staged_parent"))
	}
	cleanup()
	t.Cleanup(cleanup)
	for _, s := range []string{
		"CREATE TABLE " + q("staged_parent") + " (id INT PRIMARY KEY, name VARCHAR(50)) ENGINE=InnoDB",
		"CREATE TABLE " + q("staged_child") + " (id INT PRIMARY KEY, parent_id INT, FOREIGN KEY (parent_id) REFERENCES " + q("staged_parent") + "(id)) ENGINE=InnoDB",
		"INSERT INTO " + q("staged_parent") + " VALUES (1, 'asli')",
		"INSERT INTO " + q("staged_child") + " VALUES (10, 1)",
	} {
		if _, err := db.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	file, err := Run(ctx, db, Options{Dir: dir, DSN: dsn})
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(ctx, "UPDATE "+q("staged_parent")+" SET name = 'diubah'")

	// A dump that breaks half way: valid start and end, an error inside.
	broken := gzFile(t, dir, "staged-test_broken.sql.gz", "-- MySQL dump\nCREATE TABLE a (id INT);\nINSERT INTO nope VALUES (1);\n-- Dump completed\n")
	if err := Restore(ctx, db, broken, "", Options{DSN: dsn}); err == nil || !strings.Contains(err.Error(), "not changed") {
		t.Fatalf("broken dump: %v", err)
	}
	if got := names(t, db, "SELECT name FROM "+q("staged_parent")); len(got) != 1 || got[0] != "diubah" {
		t.Fatalf("the failed restore changed live data: %v", got)
	}
	if left := names(t, db, "SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME LIKE ?", live+"\\_rs\\_%"); len(left) != 0 {
		t.Fatalf("staging database left behind: %v", left)
	}

	// The real restore.
	if err := Restore(ctx, db, file, "", Options{DSN: dsn}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "SELECT name FROM "+q("staged_parent")); len(got) != 1 || got[0] != "asli" {
		t.Fatalf("after restore: %v", got)
	}
	// The foreign key still holds on the restored tables.
	if _, err := db.Exec(ctx, "INSERT INTO "+q("staged_child")+" VALUES (11, 99)"); err == nil {
		t.Fatal("foreign key lost in the restore")
	}
	olds := names(t, db, "SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME LIKE ?", live+"\\_old\\_%")
	if len(olds) != 1 {
		t.Fatalf("old tables should be kept in one database: %v", olds)
	}
	if got := names(t, db, "SELECT name FROM "+q(olds[0])+"."+q("staged_parent")); len(got) != 1 || got[0] != "diubah" {
		t.Fatalf("the kept old table: %v", got)
	}

	// Views cannot be swapped: refused before anything changes.
	db.Exec(ctx, "CREATE VIEW "+q("staged_view")+" AS SELECT id FROM "+q("staged_parent"))
	db.Exec(ctx, "UPDATE "+q("staged_parent")+" SET name = 'lagi'")
	if err := Restore(ctx, db, file, "", Options{DSN: dsn}); err == nil || !strings.Contains(err.Error(), "views") {
		t.Fatalf("restore with a view: %v", err)
	}
	if got := names(t, db, "SELECT name FROM "+q("staged_parent")); got[0] != "lagi" {
		t.Fatalf("a refused restore changed data: %v", got)
	}
	// Direct still works for such databases.
	if err := Restore(ctx, db, file, "", Options{DSN: dsn, Direct: true}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, "SELECT name FROM "+q("staged_parent")); got[0] != "asli" {
		t.Fatalf("direct restore: %v", got)
	}
}

func sqliteDB(t *testing.T, path string) *database.DB {
	t.Helper()
	sqldb, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqldb.Close() })
	d, _ := database.DialectFor("sqlite")
	return database.Wrap("app", sqldb, d)
}

// Backups started at the same moment get their own files and do not break
// each other.
func TestConcurrentBackups(t *testing.T) {
	dir := t.TempDir()
	db := sqliteDB(t, filepath.Join(dir, "app.db"))
	ctx := context.Background()
	db.Exec(ctx, "CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)")
	db.Exec(ctx, "INSERT INTO t (v) VALUES ('x')")
	out := filepath.Join(dir, "backups")
	var wg sync.WaitGroup
	files := make([]string, 4)
	errs := make([]error, 4)
	for i := range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			files[i], errs[i] = Run(ctx, db, Options{Dir: out})
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for i := range 4 {
		if errs[i] != nil {
			t.Fatalf("backup %d: %v", i, errs[i])
		}
		if seen[files[i]] {
			t.Fatalf("two backups share %s", files[i])
		}
		seen[files[i]] = true
		if err := Verify(files[i]); err != nil {
			t.Fatalf("backup %d does not verify: %v", i, err)
		}
	}
	if parts, _ := filepath.Glob(filepath.Join(out, "*.part")); len(parts) != 0 {
		t.Fatalf("temporary files left: %v", parts)
	}
	list, _ := List(out, "app")
	if len(list) != 4 {
		t.Fatalf("List: %v", list)
	}
}

type brokenReader struct {
	r io.Reader
	n int
}

func (b *brokenReader) Read(p []byte) (int, error) {
	if b.n <= 0 {
		return 0, errors.New("connection lost")
	}
	if len(p) > b.n {
		p = p[:b.n]
	}
	n, err := b.r.Read(p)
	b.n -= n
	return n, err
}

// A restore cut off half way (a lost connection, a full disk) leaves the
// database file as it was, with no temporary file.
func TestInterruptedSQLiteRestoreKeepsTheDatabase(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "app.db")
	db := sqliteDB(t, target)
	ctx := context.Background()
	db.Exec(ctx, "CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)")
	db.Exec(ctx, "INSERT INTO t (v) VALUES ('sebelum')")
	file, err := Run(ctx, db, Options{Dir: filepath.Join(dir, "b")})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(target)
	f, _ := os.Open(file)
	zr, _ := gzip.NewReader(f)
	raw, _ := io.ReadAll(zr)
	f.Close()
	if err := restoreSQLite(&brokenReader{r: bytes.NewReader(raw), n: len(raw) / 2}, target); err == nil {
		t.Fatal("an interrupted restore must fail")
	}
	after, _ := os.ReadFile(target)
	if !bytes.Equal(before, after) {
		t.Fatal("the database file changed after an interrupted restore")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "app.db.restore*")); len(left) != 0 {
		t.Fatalf("temporary restore file left: %v", left)
	}
}
