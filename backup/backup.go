// Package backup copies the database to a compressed file and can restore it.
//
// SQLite uses VACUUM INTO (no extra tools). PostgreSQL uses pg_dump and
// pg_restore, MySQL and MariaDB use mysqldump and mysql; those tools must be
// installed on the server. Run it from the scheduler:
//
//	s.Call("backup", func(ctx context.Context) error {
//	    _, err := backup.Run(ctx, app.DB, backup.Options{Dir: "storage/backups", Keep: 14})
//	    return err
//	}).DailyAt("02:30")
package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/database"
)

// Options for a backup.
type Options struct {
	Dir  string // where backup files go; default storage/backups
	Keep int    // keep the newest N files; 0 keeps all
	DSN  string // connection string; default DB_DSN
}

func (o *Options) defaults() {
	if o.Dir == "" {
		o.Dir = filepath.Join("storage", "backups")
	}
	if o.DSN == "" {
		o.DSN = os.Getenv("DB_DSN")
	}
}

// Run writes one backup and returns its path.
func Run(ctx context.Context, db *database.DB, o Options) (string, error) {
	o.defaults()
	if err := os.MkdirAll(o.Dir, 0o750); err != nil {
		return "", err
	}
	stamp := time.Now().UTC().Format("2006-01-02_150405")
	kind := db.Dialect.Name()
	out := filepath.Join(o.Dir, fmt.Sprintf("%s_%s.%s.gz", db.Name, stamp, ext(kind)))
	var err error
	switch kind {
	case "sqlite":
		err = sqliteBackup(ctx, db, out)
	case "postgres":
		err = dumpTo(ctx, out, "pg_dump", "--format=custom", "--no-owner", "--dbname="+o.DSN)
	case "mysql", "mariadb":
		args, e := mysqlArgs(o.DSN)
		if e != nil {
			return "", e
		}
		err = dumpTo(ctx, out, "mysqldump", append([]string{"--single-transaction", "--routines", "--triggers"}, args...)...)
	default:
		return "", fmt.Errorf("backup: %s is not supported yet", kind)
	}
	if err != nil {
		os.Remove(out)
		return "", err
	}
	return out, prune(o.Dir, db.Name, o.Keep)
}

func ext(kind string) string {
	switch kind {
	case "sqlite":
		return "sqlite"
	case "postgres":
		return "pgdump"
	}
	return "sql"
}

func sqliteBackup(ctx context.Context, db *database.DB, out string) error {
	tmp := strings.TrimSuffix(out, ".gz") + ".tmp"
	os.Remove(tmp)
	if _, err := db.Exec(ctx, "VACUUM INTO ?", tmp); err != nil {
		return err
	}
	defer os.Remove(tmp)
	f, err := os.Open(tmp)
	if err != nil {
		return err
	}
	defer f.Close()
	return gzipTo(out, f)
}

func dumpTo(ctx context.Context, out, tool string, args ...string) error {
	if _, err := exec.LookPath(tool); err != nil {
		return fmt.Errorf("backup: %s is not installed on this server", tool)
	}
	cmd := exec.CommandContext(ctx, tool, cleanArgs(args)...)
	cmd.Env = append(os.Environ(), extraEnv(args)...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	gzErr := gzipTo(out, pipe)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("backup: %s failed: %s", tool, strings.TrimSpace(stderr.String()))
	}
	return gzErr
}

// passwords go through the environment, never the command line, so they do
// not show in the process list.
func extraEnv(args []string) []string {
	var env []string
	for _, a := range args {
		if p, ok := strings.CutPrefix(a, "--password-env="); ok {
			env = append(env, "MYSQL_PWD="+p)
		}
	}
	return env
}

func cleanArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if !strings.HasPrefix(a, "--password-env=") {
			out = append(out, a)
		}
	}
	return out
}

func gzipTo(out string, r io.Reader) error {
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(f)
	if _, err := io.Copy(zw, r); err != nil {
		f.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// mysqlArgs turns user:pass@tcp(host:3306)/db?x into mysqldump flags.
func mysqlArgs(dsn string) ([]string, error) {
	at := strings.LastIndex(dsn, "@")
	slash := strings.LastIndex(dsn, "/")
	if at < 0 || slash < at {
		return nil, fmt.Errorf("backup: cannot read the MySQL DSN")
	}
	userPass, addr, name := dsn[:at], dsn[at+1:slash], dsn[slash+1:]
	if q := strings.Index(name, "?"); q >= 0 {
		name = name[:q]
	}
	user, pass, _ := strings.Cut(userPass, ":")
	host, port := "127.0.0.1", "3306"
	if a, ok := strings.CutPrefix(addr, "tcp("); ok {
		a = strings.TrimSuffix(a, ")")
		h, p, found := strings.Cut(a, ":")
		host = h
		if found {
			port = p
		}
	}
	args := []string{"--host=" + host, "--port=" + port, "--user=" + user}
	if pass != "" {
		args = append(args, "--password-env="+pass)
	}
	return append(args, name), nil
}

// List returns backup files of a connection, newest first.
func List(dir, conn string) ([]string, error) {
	if dir == "" {
		dir = filepath.Join("storage", "backups")
	}
	files, err := filepath.Glob(filepath.Join(dir, conn+"_*.gz"))
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	return files, err
}

func prune(dir, conn string, keep int) error {
	if keep <= 0 {
		return nil
	}
	files, err := List(dir, conn)
	if err != nil {
		return err
	}
	for i := keep; i < len(files); i++ {
		os.Remove(files[i])
	}
	return nil
}

// Restore loads a backup file back into the database. For SQLite, target is
// the database file path (the app must be stopped first).
func Restore(ctx context.Context, db *database.DB, file, target string, o Options) error {
	o.defaults()
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer zr.Close()
	switch db.Dialect.Name() {
	case "sqlite":
		if target == "" {
			target = sqlitePath(o.DSN)
		}
		tmp := target + ".restore"
		out, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, zr); err != nil {
			out.Close()
			return err
		}
		out.Close()
		return os.Rename(tmp, target)
	case "postgres":
		return feed(ctx, zr, "pg_restore", "--clean", "--if-exists", "--no-owner", "--dbname="+o.DSN)
	case "mysql", "mariadb":
		args, err := mysqlArgs(o.DSN)
		if err != nil {
			return err
		}
		return feed(ctx, zr, "mysql", args...)
	}
	return fmt.Errorf("backup: restore for %s is not supported yet", db.Dialect.Name())
}

func feed(ctx context.Context, r io.Reader, tool string, args ...string) error {
	if _, err := exec.LookPath(tool); err != nil {
		return fmt.Errorf("backup: %s is not installed on this server", tool)
	}
	cmd := exec.CommandContext(ctx, tool, cleanArgs(args)...)
	cmd.Env = append(os.Environ(), extraEnv(args)...)
	cmd.Stdin = r
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("backup: %s failed: %s", tool, strings.TrimSpace(string(out)))
	}
	return nil
}

func sqlitePath(dsn string) string {
	p := strings.TrimPrefix(dsn, "file:")
	if i := strings.Index(p, "?"); i >= 0 {
		p = p[:i]
	}
	if u, err := url.PathUnescape(p); err == nil {
		return u
	}
	return p
}

// Clean keeps the newest keep backups of a connection and removes the rest.
func Clean(dir, conn string, keep int) (int, error) {
	files, err := List(dir, conn)
	if err != nil || keep <= 0 || len(files) <= keep {
		return 0, err
	}
	if err := prune(dir, conn, keep); err != nil {
		return 0, err
	}
	return len(files) - keep, nil
}

// Verify reads a backup file to the end and checks that it is a complete
// dump of the kind the name says: an SQLite file, or a PostgreSQL or MySQL
// dump that ends normally. It does not load it into a database.
func Verify(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("not a gzip file: %w", err)
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(zr, head)
	head = head[:n]
	tail := make([]byte, 0, 4096)
	buf := make([]byte, 32<<10)
	total := int64(n)
	for {
		m, err := zr.Read(buf)
		total += int64(m)
		tail = append(tail, buf[:m]...)
		if len(tail) > 4096 {
			tail = tail[len(tail)-4096:]
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("the file is cut off or damaged: %w", err)
		}
	}
	if total == 0 {
		return errors.New("the backup is empty")
	}
	if total <= int64(len(head))+int64(len(tail)) {
		tail = append(append([]byte{}, head...), tail...)
	}
	switch {
	case strings.HasSuffix(file, ".sqlite.gz"):
		if !bytes.HasPrefix(head, []byte("SQLite format 3\x00")) {
			return errors.New("not an SQLite database file")
		}
	case strings.HasSuffix(file, ".pgdump.gz"):
		if !bytes.HasPrefix(head, []byte("PGDMP")) {
			return errors.New("not a pg_dump file")
		}
	case strings.HasSuffix(file, ".sql.gz"):
		if !bytes.Contains(head, []byte("dump")) || !bytes.Contains(tail, []byte("Dump completed")) {
			return errors.New("the dump has no normal start and end; it may be cut off")
		}
	}
	return nil
}
