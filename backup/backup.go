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
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/database"
)

// Options for a backup.
type Options struct {
	Dir  string // where backup files go; default storage/backups
	Keep int    // keep the newest N files; 0 keeps all
	DSN  string // connection string; default DB_DSN, or DATABASE_URL
	// Direct restores MySQL and MariaDB straight into the live database,
	// statement by statement, as before staging existed. Use it only when
	// the database user may not create databases; a failure half way then
	// leaves some tables restored and others not.
	Direct bool
}

func (o *Options) defaults() {
	if o.Dir == "" {
		o.Dir = filepath.Join("storage", "backups")
	}
	if o.DSN == "" {
		o.DSN = database.ConfigFromEnv("").DSN
	}
}

// Run writes one backup and returns its path.
func Run(ctx context.Context, db *database.DB, o Options) (string, error) {
	o.defaults()
	if err := os.MkdirAll(o.Dir, 0o750); err != nil {
		return "", err
	}
	// Microseconds and a random part keep two backups that start in the same
	// second (two servers, an overlapping cron) from sharing a file name.
	stamp := time.Now().UTC().Format("2006-01-02_150405.000000") + "-" + randomHex(3)
	kind := db.Dialect.Name()
	out := filepath.Join(o.Dir, fmt.Sprintf("%s_%s.%s.gz", db.Name, stamp, ext(kind)))
	var err error
	switch kind {
	case "sqlite":
		err = sqliteBackup(ctx, db, out)
	case "postgres":
		err = dumpTo(ctx, out, "pg_dump", append([]string{"--format=custom", "--no-owner"}, pgArgs(o.DSN)...)...)
	case "mysql", "mariadb":
		args, e := mysqlArgs(o.DSN)
		if e != nil {
			return "", e
		}
		err = dumpTo(ctx, out, "mysqldump", append(append([]string{"--single-transaction", "--routines", "--triggers"}, mysqldumpExtra()...), args...)...)
	default:
		return "", fmt.Errorf("backup: %s is not supported yet", kind)
	}
	if err != nil {
		os.Remove(out)
		return "", err
	}
	// Check the finished file before old backups are pruned, so a broken
	// backup never replaces good ones.
	if err := Verify(out); err != nil {
		os.Remove(out)
		return "", fmt.Errorf("backup: the new backup failed its check and was removed: %w", err)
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
	// VACUUM INTO accepts an empty file: make it first, so the copy of the
	// whole database is never readable by others, not even while it is made.
	empty, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := empty.Close(); err != nil {
		return err
	}
	defer os.Remove(tmp)
	if _, err := db.Exec(ctx, "VACUUM INTO ?", tmp); err != nil {
		return err
	}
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
	if gzErr != nil && cmd.Process != nil {
		// Writing failed (a full disk, for example): stop the dump tool, which
		// would otherwise wait forever for us to read its output.
		_ = cmd.Process.Kill()
	}
	if err := cmd.Wait(); err != nil && gzErr == nil {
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
		if p, ok := strings.CutPrefix(a, "--pg-password-env="); ok {
			env = append(env, "PGPASSWORD="+p)
		}
	}
	return env
}

func cleanArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if !strings.HasPrefix(a, "--password-env=") && !strings.HasPrefix(a, "--pg-password-env=") {
			out = append(out, a)
		}
	}
	return out
}

// gzipTo writes r compressed to out. It writes to out.part first and renames
// it at the end, so a crash or a full disk never leaves a file under the
// final name that looks like a complete backup.
//
// The .part file has a unique name, so two backups running at once never
// write into or remove each other's file, and the final name is taken with
// a hard link, which fails instead of replacing a file that already exists.
func gzipTo(out string, r io.Reader) error {
	if _, err := os.Stat(out); err == nil {
		return fmt.Errorf("backup: %s already exists", out)
	}
	f, err := os.CreateTemp(filepath.Dir(out), filepath.Base(out)+".*.part")
	if err != nil {
		return err
	}
	part := f.Name()
	fail := func(err error) error {
		f.Close()
		os.Remove(part)
		return err
	}
	zw := gzip.NewWriter(f)
	if _, err := io.Copy(zw, r); err != nil {
		return fail(err)
	}
	if err := zw.Close(); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(part)
		return err
	}
	defer os.Remove(part)
	if err := os.Link(part, out); err != nil {
		return fmt.Errorf("backup: cannot finish %s: %w", out, err)
	}
	return nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// pgArgs passes a PostgreSQL DSN to pg_dump and pg_restore with its password
// moved to PGPASSWORD, so other users of the server cannot read it from the
// process list. It handles both postgres://user:pass@host/db and
// "host=... password=..." forms.
func pgArgs(dsn string) []string {
	if u, err := url.Parse(dsn); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		pass, has := "", false
		if u.User != nil {
			if pass, has = u.User.Password(); has {
				u.User = url.User(u.User.Username())
			}
		}
		if q := u.Query(); q.Has("password") {
			pass, has = q.Get("password"), true
			q.Del("password")
			u.RawQuery = q.Encode()
		}
		if has {
			return []string{"--dbname=" + u.String(), "--pg-password-env=" + pass}
		}
		return []string{"--dbname=" + dsn}
	}
	var keep []string
	var pass string
	for _, p := range pgPairs(dsn) {
		if p[0] == "password" {
			pass = p[1]
			continue
		}
		v := p[1]
		if v == "" || strings.ContainsAny(v, " '\\") {
			v = "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(v) + "'"
		}
		keep = append(keep, p[0]+"="+v)
	}
	args := []string{"--dbname=" + strings.Join(keep, " ")}
	if pass != "" {
		args = append(args, "--pg-password-env="+pass)
	}
	return args
}

// pgPairs reads "key=value key2='quoted value'" the way libpq does, so a
// password with spaces or quotes is never split into the command line.
func pgPairs(s string) [][2]string {
	var out [][2]string
	const space = " \t\r\n"
	for {
		s = strings.TrimLeft(s, space)
		key, rest, ok := strings.Cut(s, "=")
		if !ok {
			return out
		}
		rest = strings.TrimLeft(rest, space)
		quoted := strings.HasPrefix(rest, "'")
		if quoted {
			rest = rest[1:]
		}
		var v strings.Builder
		i := 0
		for ; i < len(rest); i++ {
			c := rest[i]
			if c == '\\' && i+1 < len(rest) {
				i++
				v.WriteByte(rest[i])
				continue
			}
			if quoted && c == '\'' || !quoted && strings.IndexByte(space, c) >= 0 {
				i++
				break
			}
			v.WriteByte(c)
		}
		out = append(out, [2]string{strings.TrimSpace(key), v.String()})
		s = rest[min(i, len(rest)):]
	}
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
//
// The file is checked with Verify first, so a cut-off or wrong file is
// refused before anything changes. SQLite: the current database (with its
// -wal and -shm files) is kept beside it as NAME.before-restore-TIME, and the
// new file replaces it in one rename. PostgreSQL restores in one transaction,
// so a failure leaves the database as it was.
//
// MySQL and MariaDB cannot restore a whole dump in one transaction, so the
// dump is loaded into a new staging database first (NAME_rs_TIME). Only when
// it loaded completely are all tables swapped in with one RENAME TABLE
// statement, which MySQL runs as one atomic step; the old tables move to
// NAME_old_TIME, kept so you can go back (drop it when you no longer need
// it). A failure before the swap leaves the live database untouched and the
// staging database is dropped. This needs the right to create databases,
// and does not support views, triggers, procedures or events in the live
// or dumped database (RENAME TABLE cannot move them); such a restore is
// refused before anything changes. Options.Direct loads straight into the
// live database instead, statement by statement, which is not atomic.
func Restore(ctx context.Context, db *database.DB, file, target string, o Options) error {
	o.defaults()
	if err := Verify(file); err != nil {
		return fmt.Errorf("backup: %s cannot be restored: %w", file, err)
	}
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
		return restoreSQLite(zr, target)
	case "postgres":
		if pgClientNewer(ctx, db) {
			return restorePGFromSQL(ctx, zr, o.DSN)
		}
		return feed(ctx, zr, "pg_restore", append([]string{"--clean", "--if-exists", "--no-owner", "--single-transaction"}, pgArgs(o.DSN)...)...)
	case "mysql", "mariadb":
		args, err := mysqlArgs(o.DSN)
		if err != nil {
			return err
		}
		if o.Direct {
			return feed(ctx, zr, "mysql", args...)
		}
		return restoreMySQLStaged(ctx, db, zr, args)
	}
	return fmt.Errorf("backup: restore for %s is not supported yet", db.Dialect.Name())
}

// restoreSQLite puts the backup in place of target without ever leaving a
// half-written database: write beside it, check it, keep the old files, then
// rename. The old -wal and -shm files must move too; SQLite would otherwise
// replay the old database's journal into the restored file and corrupt it.
func restoreSQLite(r io.Reader, target string) error {
	if target == "" {
		return errors.New("backup: no SQLite file to restore into (set DB_DSN or pass target)")
	}
	tmp := target + ".restore"
	os.Remove(tmp)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		return fail(err)
	}
	if err := out.Sync(); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	head := make([]byte, 16)
	if f, err := os.Open(tmp); err == nil {
		_, _ = io.ReadFull(f, head)
		f.Close()
	}
	if !bytes.Equal(head, []byte("SQLite format 3\x00")) {
		os.Remove(tmp)
		return errors.New("backup: the restored file is not an SQLite database; nothing was changed")
	}
	if _, err := os.Stat(target); err == nil {
		keep := target + ".before-restore-" + time.Now().UTC().Format("20060102-150405")
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if _, err := os.Stat(target + suffix); err == nil {
				if err := os.Rename(target+suffix, keep+suffix); err != nil {
					os.Remove(tmp)
					return fmt.Errorf("backup: could not set the current database aside: %w", err)
				}
			}
		}
	}
	return os.Rename(tmp, target)
}

// mysqldumpExtra turns off column statistics on MySQL 8's mysqldump. They
// are not needed to restore, and asking for them fails on MariaDB servers
// ("Unknown table 'COLUMN_STATISTICS'"), which often sit behind a MySQL
// client.
var mysqldumpExtra = sync.OnceValue(func() []string {
	out, _ := exec.Command("mysqldump", "--help").CombinedOutput()
	if strings.Contains(string(out), "column-statistics") {
		return []string{"--column-statistics=0"}
	}
	return nil
})

// pgClientNewer reports whether pg_restore is from a newer PostgreSQL than
// the server. Newer archives start with settings the old server does not
// know (PostgreSQL 17 added SET transaction_timeout), which would abort the
// whole restore.
func pgClientNewer(ctx context.Context, db *database.DB) bool {
	out, err := exec.CommandContext(ctx, "pg_restore", "--version").Output()
	if err != nil {
		return false
	}
	client := majorVersion(string(out))
	rows, err := db.Query(ctx, "SHOW server_version_num")
	if err != nil {
		return false
	}
	defer rows.Close()
	var num string
	if !rows.Next() || rows.Scan(&num) != nil {
		return false
	}
	n, err := strconv.Atoi(strings.TrimSpace(num))
	return err == nil && client > 0 && client > n/10000
}

// majorVersion reads 18 from "pg_restore (PostgreSQL) 18.7 (Ubuntu ...)".
func majorVersion(s string) int {
	if i := strings.Index(s, ")"); i >= 0 {
		s = s[i+1:]
	}
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0
	}
	major, _, _ := strings.Cut(f[0], ".")
	n, _ := strconv.Atoi(major)
	return n
}

// restorePGFromSQL restores through SQL text: pg_restore writes the archive
// as SQL, settings the older server does not know are dropped, and psql runs
// the rest in one transaction that stops at the first error, so a failure
// changes nothing.
func restorePGFromSQL(ctx context.Context, r io.Reader, dsn string) error {
	for _, tool := range []string{"pg_restore", "psql"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("backup: %s is not installed on this server", tool)
		}
	}
	conn := pgArgs(dsn)
	dump := exec.CommandContext(ctx, "pg_restore", "--clean", "--if-exists", "--no-owner", "--file=-")
	dump.Stdin = r
	sqlOut, err := dump.StdoutPipe()
	if err != nil {
		return err
	}
	var dumpErr strings.Builder
	dump.Stderr = &dumpErr
	apply := exec.CommandContext(ctx, "psql", append([]string{"--quiet", "--no-psqlrc", "--single-transaction", "--set=ON_ERROR_STOP=1"}, cleanArgs(conn)...)...)
	apply.Env = append(os.Environ(), extraEnv(conn)...)
	pr, pw := io.Pipe()
	apply.Stdin = pr
	var applyOut strings.Builder
	apply.Stdout, apply.Stderr = &applyOut, &applyOut
	if err := dump.Start(); err != nil {
		return err
	}
	if err := apply.Start(); err != nil {
		_ = dump.Process.Kill()
		_ = dump.Wait()
		return err
	}
	go func() {
		sc := bufio.NewScanner(sqlOut)
		sc.Buffer(make([]byte, 64<<10), 256<<20) // COPY rows can be long
		var werr error
		for sc.Scan() && werr == nil {
			line := sc.Text()
			if strings.HasPrefix(line, "SET transaction_timeout") {
				continue
			}
			_, werr = io.WriteString(pw, line+"\n")
		}
		if werr == nil {
			werr = sc.Err()
		}
		pw.CloseWithError(werr)
	}()
	applyErr := apply.Wait()
	_ = pr.Close()
	if applyErr != nil {
		_ = dump.Process.Kill() // nobody reads its output any more
	}
	dumpWaitErr := dump.Wait()
	if applyErr != nil {
		return fmt.Errorf("backup: psql failed: %s", strings.TrimSpace(applyOut.String()))
	}
	if dumpWaitErr != nil {
		return fmt.Errorf("backup: pg_restore failed: %s", strings.TrimSpace(dumpErr.String()))
	}
	return nil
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
