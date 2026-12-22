package migrate

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/errs"
)

// ARVES GO stores every time in UTC. An app moved from another system often
// has old rows written in local time, such as WIB (+07:00). ConvertToUTC moves
// those rows to UTC once, for all tables in one transaction.

// UTCOptions says how ConvertToUTC reads the old data.
type UTCOptions struct {
	Offset time.Duration // what the old times are ahead of UTC: 7h for WIB
	// Zoned also moves timestamptz (PostgreSQL) and datetimeoffset (SQL
	// Server) columns. Those keep a zone, so they are usually right already.
	Zoned bool
	Skip  []string // "table" or "table.column" to leave alone
	Apply bool     // false only reports what would change
}

// UTCTable is what ConvertToUTC does with one table.
type UTCTable struct {
	Name    string
	Columns []string // columns that move
	Rows    int64
	Before  string // newest value of the first column now
	After   string // and after the move
	Skipped string // why the table is left alone, or ""

	self []string // other time columns, written back so MySQL keeps them
}

const utcFlag = "utc_times"

// Tables the framework writes in UTC itself, with the migration that makes
// each one. A table with the same name from the old system is still moved.
var utcTables = map[string]string{
	"jobs":             "0000_00_00_000010_create_jobs_tables",
	"failed_jobs":      "0000_00_00_000010_create_jobs_tables",
	"notifications":    "0000_00_00_000020_create_notifications_table",
	"panel_activities": "0000_00_00_000040_create_panel_activities_table",
	"panel_settings":   "0000_00_00_000041_create_panel_settings_table",
	"user_sessions":    "0000_00_00_000050_create_user_sessions_table",
	"user_two_factors": "0000_00_00_000051_create_user_two_factors_table",
	"schedule_locks":   "0000_00_00_000060_create_schedule_locks_table",
}

// ParseOffset reads "+07:00" as seven hours.
func ParseOffset(s string) (time.Duration, error) {
	t, err := time.Parse("-07:00", s)
	if err != nil {
		return 0, errs.New("ARV-MIG-004", fmt.Sprintf("--from must look like +07:00, not %q", s))
	}
	_, sec := t.Zone()
	d := time.Duration(sec) * time.Second
	if d == 0 || d < -14*time.Hour || d > 14*time.Hour {
		return 0, errs.New("ARV-MIG-004", fmt.Sprintf("offset %q is zero or out of range", s))
	}
	return d, nil
}

// ConvertToUTC subtracts o.Offset from the date and time columns of every
// table. DATE columns, empty values and years before 1901 stay as they are.
// The offset is fixed, so do not use it for a zone with daylight saving.
//
// Make a backup first and stop the app, so nothing new is written in between.
// After a successful run it records a flag and refuses to run again.
func ConvertToUTC(ctx context.Context, db *database.DB, o UTCOptions) ([]UTCTable, error) {
	d := db.Dialect
	switch d.Name() {
	case "mysql", "mariadb", "postgres", "sqlserver":
	default:
		return nil, errs.New("ARV-MIG-004", "database "+d.Name()+" is not supported")
	}
	if o.Offset == 0 {
		return nil, errs.New("ARV-MIG-004", "the offset is empty")
	}
	s := &Schema{DB: db, Ctx: ctx}
	flagged, err := s.HasTable("arves_flags")
	if err != nil {
		return nil, err
	}
	if flagged {
		if at, err := flagTime(ctx, db); err != nil {
			return nil, err
		} else if at != "" {
			return nil, errs.New("ARV-MIG-005", at)
		}
	}
	tables, err := timeTables(ctx, db, o)
	if err != nil {
		return nil, err
	}
	if err := skipOwn(s, tables); err != nil {
		return nil, err
	}
	for i := range tables {
		if tables[i].Skipped == "" {
			if err := preview(ctx, db, &tables[i], o.Offset); err != nil {
				return nil, err
			}
		}
	}
	if !o.Apply {
		return tables, nil
	}
	triggers, err := guard(ctx, db, tables)
	if err != nil {
		return tables, err
	}
	if !flagged { // outside the transaction: MySQL commits on CREATE TABLE
		err := s.Create("arves_flags", func(t *Table) {
			t.String("name", 100)
			t.String("done_at", 40)
			t.Unique("name")
		})
		if err != nil {
			return tables, err
		}
	}
	err = db.Transaction(ctx, func(tx *database.DB) error {
		// The flag goes first: its unique name stops a second run that
		// starts at the same time.
		ins := "INSERT INTO " + d.Quote("arves_flags") + " (" + d.Quote("name") + ", " + d.Quote("done_at") + ") VALUES (?, ?)"
		if _, err := tx.Exec(ctx, rebind(d, ins), utcFlag, time.Now().UTC().Format(time.RFC3339)); err != nil {
			return err
		}
		for _, t := range tables {
			if t.Skipped != "" {
				continue
			}
			if err := shift(ctx, tx, t, o.Offset, triggers[t.Name]); err != nil {
				return fmt.Errorf("%s: %w", t.Name, err)
			}
		}
		return nil
	})
	return tables, err
}

func flagTime(ctx context.Context, db *database.DB) (string, error) {
	d := db.Dialect
	q := "SELECT " + d.Quote("done_at") + " FROM " + d.Quote("arves_flags") + " WHERE " + d.Quote("name") + " = " + d.Placeholder(1)
	found, err := queryStrings(ctx, db, 1, q, utcFlag)
	if err != nil || len(found) == 0 {
		return "", err
	}
	return found[0][0], nil
}

// queryStrings reads every row of a query with n columns as text.
func queryStrings(ctx context.Context, db *database.DB, n int, q string, args ...any) ([][]string, error) {
	rows, err := db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][]string
	for rows.Next() {
		vals := make([]any, n)
		ptrs := make([]any, n)
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		line := make([]string, n)
		for i, v := range vals {
			line[i] = text(v)
		}
		out = append(out, line)
	}
	return out, rows.Err()
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(x)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	}
	return fmt.Sprint(v)
}

// timeColumnsSQL lists table, column, type and whether the column is computed.
var timeColumnsSQL = map[string]string{
	"mysql": `SELECT c.table_name, c.column_name, c.data_type,
	CASE WHEN UPPER(c.extra) LIKE '% GENERATED%' THEN '1' ELSE '0' END
FROM information_schema.columns c
JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
WHERE c.table_schema = DATABASE() AND t.table_type = 'BASE TABLE' AND c.data_type IN ('datetime', 'timestamp')
ORDER BY c.table_name, c.ordinal_position`,
	// Partitions and child tables are left out: updating the parent moves them.
	"postgres": `SELECT c.table_name, c.column_name, c.data_type,
	CASE WHEN c.is_generated = 'ALWAYS' THEN '1' ELSE '0' END
FROM information_schema.columns c
JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
WHERE c.table_schema = current_schema() AND t.table_type = 'BASE TABLE'
	AND c.data_type IN ('timestamp without time zone', 'timestamp with time zone')
	AND NOT EXISTS (SELECT 1 FROM pg_inherits i
		WHERE i.inhrelid = (quote_ident(c.table_schema) || '.' || quote_ident(c.table_name))::regclass)
ORDER BY c.table_name, c.ordinal_position`,
	"sqlserver": `SELECT t.name, c.name, ty.name,
	CASE WHEN c.is_computed = 1 OR c.generated_always_type <> 0 THEN '1' ELSE '0' END
FROM sys.tables t
JOIN sys.columns c ON c.object_id = t.object_id
JOIN sys.types ty ON ty.user_type_id = c.user_type_id
WHERE t.schema_id = SCHEMA_ID() AND t.is_ms_shipped = 0 AND t.temporal_type <> 1
	AND ty.name IN ('datetime', 'datetime2', 'smalldatetime', 'datetimeoffset')
ORDER BY t.name, c.column_id`,
}

func timeTables(ctx context.Context, db *database.DB, o UTCOptions) ([]UTCTable, error) {
	name := db.Dialect.Name()
	if name == "mariadb" {
		name = "mysql"
	}
	cols, err := queryStrings(ctx, db, 4, timeColumnsSQL[name])
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	var out []UTCTable
	for _, c := range cols {
		table, col, kind, computed := c[0], c[1], strings.ToLower(c[2]), c[3] == "1"
		if len(out) == 0 || out[len(out)-1].Name != table {
			out = append(out, UTCTable{Name: table})
		}
		t := &out[len(out)-1]
		if computed {
			continue
		}
		zoned := kind == "timestamp with time zone" || kind == "datetimeoffset"
		full := table + "." + col
		switch {
		case slices.Contains(o.Skip, table):
			used[table], t.Skipped = true, "--skip"
		case slices.Contains(o.Skip, full):
			used[full] = true
			t.self = append(t.self, col)
		case zoned && !o.Zoned:
			t.self = append(t.self, col)
		default:
			t.Columns = append(t.Columns, col)
		}
	}
	for i := range out {
		if out[i].Skipped == "" && len(out[i].Columns) == 0 {
			out[i].Skipped = "no column to move (zoned columns need --include-zoned)"
		}
	}
	// A typo in --skip must not silently convert what should have stayed.
	for _, name := range o.Skip {
		if !used[name] {
			return nil, errs.New("ARV-MIG-004", fmt.Sprintf("--skip=%s matches no time column", name))
		}
	}
	return out, nil
}

// skipOwn leaves the framework's own tables alone.
func skipOwn(s *Schema, tables []UTCTable) error {
	ran := map[string]bool{}
	ok, err := s.HasTable("migrations")
	if err != nil {
		return err
	}
	if ok {
		d := s.d()
		// Another system may have its own "migrations" table without a
		// name column; then no framework table was made yet.
		names, err := queryStrings(s.Ctx, s.DB, 1, "SELECT "+d.Quote("name")+" FROM "+d.Quote("migrations"))
		if err == nil {
			for _, n := range names {
				ran[n[0]] = true
			}
		}
	}
	for i := range tables {
		t := &tables[i]
		if t.Name == "migrations" || t.Name == "arves_flags" || ran[utcTables[t.Name]] {
			t.Skipped = "made by ARVES GO, already UTC"
		}
	}
	return nil
}

// shiftExpr moves one column. The year check leaves empty, zero and "forever"
// values alone, which would otherwise overflow.
func shiftExpr(d database.Dialect, col string, offset time.Duration) string {
	q, sec := d.Quote(col), int64(offset/time.Second)
	var year, moved string
	switch d.Name() {
	case "postgres":
		year, moved = "EXTRACT(YEAR FROM "+q+")", fmt.Sprintf("%s - INTERVAL '%d seconds'", q, sec)
	case "sqlserver":
		year, moved = "YEAR("+q+")", fmt.Sprintf("DATEADD(second, %d, %s)", -sec, q)
	default:
		year, moved = "YEAR("+q+")", fmt.Sprintf("%s - INTERVAL %d SECOND", q, sec)
	}
	return "CASE WHEN " + year + " BETWEEN 1901 AND 8999 THEN " + moved + " ELSE " + q + " END"
}

// preview counts the rows and reads the newest value, before and after.
func preview(ctx context.Context, db *database.DB, t *UTCTable, offset time.Duration) error {
	d := db.Dialect
	col := d.Quote(t.Columns[0])
	year := "YEAR(" + col + ")"
	if d.Name() == "postgres" {
		year = "EXTRACT(YEAR FROM " + col + ")"
	}
	rows, err := queryStrings(ctx, db, 1, "SELECT COUNT(*) FROM "+d.Quote(t.Name))
	if err != nil {
		return err
	}
	if _, err := fmt.Sscan(rows[0][0], &t.Rows); err != nil {
		return err
	}
	newest := "SELECT MAX(" + col + "), MAX(" + shiftExpr(d, t.Columns[0], offset) + ") FROM " + d.Quote(t.Name) +
		" WHERE " + year + " BETWEEN 1901 AND 8999"
	rows, err = queryStrings(ctx, db, 2, newest)
	if err != nil {
		return err
	}
	t.Before, t.After = rows[0][0], rows[0][1]
	return nil
}

type trigger struct{ name, mode string }

// guard refuses, before anything changes, tables whose update would not be
// undone on failure or would set other values on the side. On PostgreSQL it
// returns the triggers to pause.
func guard(ctx context.Context, db *database.DB, tables []UTCTable) (map[string][]trigger, error) {
	var q, why string
	n := 1
	switch db.Dialect.Name() {
	case "postgres":
		n = 3
		q = `SELECT c.relname, g.tgname, g.tgenabled::text FROM pg_trigger g
JOIN pg_class c ON c.oid = g.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE NOT g.tgisinternal AND g.tgenabled IN ('O', 'A') AND n.nspname = current_schema()`
	case "sqlserver":
		why = "it has an update trigger"
		q = `SELECT OBJECT_NAME(parent_id) FROM sys.triggers
WHERE parent_class = 1 AND is_disabled = 0 AND OBJECTPROPERTY(object_id, 'ExecIsUpdateTrigger') = 1`
	default:
		why = "it has an update trigger"
		q = `SELECT event_object_table FROM information_schema.triggers
WHERE event_object_schema = DATABASE() AND event_manipulation = 'UPDATE'`
		engines, err := queryStrings(ctx, db, 2, `SELECT table_name, engine FROM information_schema.tables
WHERE table_schema = DATABASE() AND engine <> 'InnoDB'`)
		if err != nil {
			return nil, err
		}
		for _, e := range engines {
			if moves(tables, e[0]) {
				return nil, errs.New("ARV-MIG-006", e[0], "engine "+e[1]+" cannot roll back")
			}
		}
	}
	rows, err := queryStrings(ctx, db, n, q)
	if err != nil {
		return nil, err
	}
	out := map[string][]trigger{}
	for _, r := range rows {
		if !moves(tables, r[0]) {
			continue
		}
		if why != "" {
			return nil, errs.New("ARV-MIG-006", r[0], why)
		}
		out[r[0]] = append(out[r[0]], trigger{r[1], r[2]})
	}
	return out, nil
}

func moves(tables []UTCTable, name string) bool {
	return slices.ContainsFunc(tables, func(t UTCTable) bool { return t.Name == name && t.Skipped == "" })
}

// shift updates all columns of one table in one statement. Listing every time
// column stops MySQL from setting an ON UPDATE CURRENT_TIMESTAMP column to now.
func shift(ctx context.Context, tx *database.DB, t UTCTable, offset time.Duration, triggers []trigger) error {
	d := tx.Dialect
	var sets []string
	for _, c := range t.Columns {
		sets = append(sets, d.Quote(c)+" = "+shiftExpr(d, c, offset))
	}
	if d.Name() == "mysql" || d.Name() == "mariadb" {
		for _, c := range t.self {
			sets = append(sets, d.Quote(c)+" = "+d.Quote(c))
		}
	}
	toggle := func(verb string, g trigger) error {
		if verb == "ENABLE" && g.mode == "A" {
			verb = "ENABLE ALWAYS"
		}
		_, err := tx.Exec(ctx, "ALTER TABLE "+d.Quote(t.Name)+" "+verb+" TRIGGER "+d.Quote(g.name))
		return err
	}
	for _, g := range triggers {
		if err := toggle("DISABLE", g); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE "+d.Quote(t.Name)+" SET "+strings.Join(sets, ", ")); err != nil {
		return err
	}
	for _, g := range triggers {
		if err := toggle("ENABLE", g); err != nil {
			return err
		}
	}
	return nil
}
