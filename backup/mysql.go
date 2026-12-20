package backup

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/database"
)

// restoreMySQLStaged loads the dump into a staging database and swaps all
// tables in with one atomic RENAME TABLE. See Restore.
func restoreMySQLStaged(ctx context.Context, db *database.DB, r io.Reader, args []string) error {
	live := args[len(args)-1]
	if live == "" {
		return fmt.Errorf("backup: the MySQL DSN names no database")
	}
	q := db.Dialect.Quote
	stamp := time.Now().UTC().Format("20060102150405")
	base := live
	if len(base) > 40 {
		base = base[:40] // database names are at most 64 characters
	}
	staging, old := base+"_rs_"+stamp, base+"_old_"+stamp

	if err := refuseNonTables(ctx, db, live, "the live database"); err != nil {
		return err
	}
	var charset, collation string
	row, err := db.Query(ctx, "SELECT DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?", live)
	if err != nil {
		return err
	}
	if row.Next() {
		row.Scan(&charset, &collation)
	}
	row.Close()
	create := "CREATE DATABASE " + q(staging)
	if validName(charset) && validName(collation) {
		create += " CHARACTER SET " + charset + " COLLATE " + collation
	}
	if _, err := db.Exec(ctx, create); err != nil {
		return fmt.Errorf("backup: cannot create the staging database %s (%v); nothing was changed. Give the user CREATE and DROP rights, or set Options.Direct", staging, err)
	}
	dropStaging := func() { db.Exec(context.WithoutCancel(ctx), "DROP DATABASE IF EXISTS "+q(staging)) }

	sargs := append(append([]string{}, args[:len(args)-1]...), staging)
	if err := feed(ctx, r, "mysql", sargs...); err != nil {
		dropStaging()
		return fmt.Errorf("%w; the live database was not changed", err)
	}
	if err := refuseNonTables(ctx, db, staging, "the backup"); err != nil {
		dropStaging()
		return err
	}
	newTables, err := tablesOf(ctx, db, staging)
	if err != nil {
		dropStaging()
		return err
	}
	if len(newTables) == 0 {
		dropStaging()
		return fmt.Errorf("backup: the backup has no tables; the live database was not changed")
	}
	liveTables, err := tablesOf(ctx, db, live)
	if err != nil {
		dropStaging()
		return err
	}
	if _, err := db.Exec(ctx, "CREATE DATABASE "+q(old)); err != nil {
		dropStaging()
		return fmt.Errorf("backup: cannot create %s for the old tables: %w; nothing was changed", old, err)
	}
	moves := make([]string, 0, len(liveTables)+len(newTables))
	for _, t := range liveTables {
		moves = append(moves, q(live)+"."+q(t)+" TO "+q(old)+"."+q(t))
	}
	for _, t := range newTables {
		moves = append(moves, q(staging)+"."+q(t)+" TO "+q(live)+"."+q(t))
	}
	// One statement: MySQL and MariaDB apply all renames or none.
	if _, err := db.Exec(ctx, "RENAME TABLE "+strings.Join(moves, ", ")); err != nil {
		dropStaging()
		db.Exec(context.WithoutCancel(ctx), "DROP DATABASE IF EXISTS "+q(old))
		return fmt.Errorf("backup: swapping the restored tables in failed (%v); the live database was not changed", err)
	}
	dropStaging() // now empty
	if len(liveTables) == 0 {
		db.Exec(ctx, "DROP DATABASE IF EXISTS "+q(old))
	}
	return nil
}

func tablesOf(ctx context.Context, db *database.DB, schema string) ([]string, error) {
	rows, err := db.Query(ctx, "SELECT TABLE_NAME FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = 'BASE TABLE' ORDER BY TABLE_NAME", schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// refuseNonTables stops a staged restore of a database with views,
// triggers, routines or events: RENAME TABLE cannot move them, so the swap
// would not be complete.
func refuseNonTables(ctx context.Context, db *database.DB, schema, what string) error {
	checks := map[string]string{
		"views":    "SELECT COUNT(*) FROM information_schema.VIEWS WHERE TABLE_SCHEMA = ?",
		"triggers": "SELECT COUNT(*) FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = ?",
		"routines": "SELECT COUNT(*) FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ?",
		"events":   "SELECT COUNT(*) FROM information_schema.EVENTS WHERE EVENT_SCHEMA = ?",
	}
	for kind, sql := range checks {
		rows, err := db.Query(ctx, sql, schema)
		if err != nil {
			return err
		}
		var n int
		if rows.Next() {
			rows.Scan(&n)
		}
		rows.Close()
		if n > 0 {
			return fmt.Errorf("backup: %s has %s, which a staged restore cannot swap in; nothing was changed. Restore with Options.Direct instead", what, kind)
		}
	}
	return nil
}

func validName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}
