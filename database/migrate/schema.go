// Package migrate creates and changes tables from Go code, the same way on
// every supported database, and keeps track of which migrations have run.
//
//	func init() {
//	    migrate.Register("2026_12_19_000001_create_products",
//	        func(s *migrate.Schema) error {
//	            return s.Create("products", func(t *migrate.Table) {
//	                t.ID()
//	                t.String("name", 120)
//	                t.Decimal("price", 12, 2)
//	                t.ForeignID("category_id").Constrained("categories").OnDelete("cascade")
//	                t.Timestamps()
//	                t.SoftDeletes()
//	            })
//	        },
//	        func(s *migrate.Schema) error { return s.Drop("products") })
//	}
package migrate

import (
	"context"
	"fmt"
	"strings"

	"github.com/Ardiputra614/arves-go/database"
)

// Schema runs table changes on one connection.
type Schema struct {
	DB  *database.DB
	Ctx context.Context
}

func (s *Schema) d() database.Dialect { return s.DB.Dialect }

// HasTable reports whether a table exists, so a migration can skip what is
// already there, for example when moving an app with an existing database.
//
//	if ok, err := s.HasTable("users"); err != nil || ok {
//	    return err
//	}
func (s *Schema) HasTable(table string) (bool, error) {
	d := s.d()
	p := d.Placeholder(1)
	var q string
	switch d.Name() {
	case "sqlite":
		q = "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = " + p + " COLLATE NOCASE"
	case "postgres":
		q = "SELECT COUNT(*) FROM information_schema.tables WHERE table_type = 'BASE TABLE' AND table_schema = ANY(current_schemas(false)) AND table_name = " + p
	case "sqlserver":
		q = "SELECT CASE WHEN OBJECT_ID(QUOTENAME(" + p + "), 'U') IS NULL THEN 0 ELSE 1 END"
	default: // mysql, mariadb
		q = "SELECT COUNT(*) FROM information_schema.tables WHERE table_type = 'BASE TABLE' AND table_schema = DATABASE() AND table_name = " + p
	}
	rows, err := s.DB.Query(s.Ctx, q, table)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	n := 0
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return false, err
		}
	}
	return n > 0, rows.Err()
}

// HasColumn reports whether a table has a column.
func (s *Schema) HasColumn(table, column string) (bool, error) {
	switch s.d().Name() {
	case "sqlite":
		return s.has("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ? COLLATE NOCASE", table, column)
	case "postgres":
		return s.has("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = ANY(current_schemas(false)) AND table_name = ? AND column_name = ?", table, column)
	case "sqlserver":
		return s.has("SELECT CASE WHEN COL_LENGTH(QUOTENAME(?), ?) IS NULL THEN 0 ELSE 1 END", table, column)
	default: // mysql, mariadb
		return s.has("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?", table, column)
	}
}

// HasIndex reports whether a table has an index with this name. The builder
// names them table_column_index and table_column_unique.
func (s *Schema) HasIndex(table, index string) (bool, error) {
	switch s.d().Name() {
	case "sqlite":
		return s.has("SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = ? COLLATE NOCASE AND name = ? COLLATE NOCASE", table, index)
	case "postgres":
		return s.has("SELECT COUNT(*) FROM pg_indexes WHERE schemaname = ANY(current_schemas(false)) AND tablename = ? AND indexname = ?", table, index)
	case "sqlserver":
		return s.has("SELECT COUNT(*) FROM sys.indexes WHERE object_id = OBJECT_ID(QUOTENAME(?)) AND name = ?", table, index)
	default: // mysql, mariadb
		return s.has("SELECT COUNT(*) FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = ? AND index_name = ?", table, index)
	}
}

func (s *Schema) has(query string, args ...any) (bool, error) {
	rows, err := s.DB.Query(s.Ctx, query, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	n := 0
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return false, err
		}
	}
	return n > 0, rows.Err()
}

// Exec runs raw SQL, for anything the builder does not cover.
func (s *Schema) Exec(sql string, args ...any) error {
	_, err := s.DB.Exec(s.Ctx, sql, args...)
	return err
}

// Create makes a new table.
func (s *Schema) Create(table string, fn func(t *Table)) error {
	t := &Table{name: table}
	fn(t)
	d := s.d()
	var parts []string
	for _, c := range t.cols {
		parts = append(parts, c.sql(d))
	}
	for _, c := range t.cols {
		if c.ref != "" {
			parts = append(parts, c.fkSQL(d, false))
		}
	}
	stmt := "CREATE TABLE " + d.Quote(table) + " (\n  " + strings.Join(parts, ",\n  ") + "\n)"
	if err := s.Exec(stmt); err != nil {
		return err
	}
	return s.indexes(t)
}

// Alter adds columns and indexes to an existing table.
func (s *Schema) Alter(table string, fn func(t *Table)) error {
	t := &Table{name: table}
	fn(t)
	d := s.d()
	for _, c := range t.cols {
		add := "ADD COLUMN "
		if d.Name() == "sqlserver" {
			add = "ADD "
		}
		col := c.sql(d)
		if c.ref != "" && d.Name() == "sqlite" {
			col += c.fkSQL(d, true)
		}
		if err := s.Exec("ALTER TABLE " + d.Quote(table) + " " + add + col); err != nil {
			return err
		}
		if c.ref != "" && d.Name() != "sqlite" {
			if err := s.Exec("ALTER TABLE " + d.Quote(table) + " ADD " + c.fkSQL(d, false)); err != nil {
				return err
			}
		}
	}
	return s.indexes(t)
}

// DropColumn removes a column. (SQLite 3.35+.)
func (s *Schema) DropColumn(table, column string) error {
	return s.Exec("ALTER TABLE " + s.d().Quote(table) + " DROP COLUMN " + s.d().Quote(column))
}

// Drop removes a table.
func (s *Schema) Drop(table string) error {
	return s.Exec("DROP TABLE " + s.d().Quote(table))
}

// DropIfExists removes a table when it is there.
func (s *Schema) DropIfExists(table string) error {
	return s.Exec("DROP TABLE IF EXISTS " + s.d().Quote(table))
}

// Rename renames a table.
func (s *Schema) Rename(from, to string) error {
	d := s.d()
	if d.Name() == "sqlserver" {
		return s.Exec("EXEC sp_rename ?, ?", from, to)
	}
	return s.Exec("ALTER TABLE " + d.Quote(from) + " RENAME TO " + d.Quote(to))
}

func (s *Schema) indexes(t *Table) error {
	d := s.d()
	for _, ix := range t.idx {
		q := make([]string, len(ix.cols))
		for i, c := range ix.cols {
			q[i] = d.Quote(c)
		}
		kind := "INDEX"
		if ix.unique {
			kind = "UNIQUE INDEX"
		}
		name := t.name + "_" + strings.Join(ix.cols, "_") + map[bool]string{true: "_unique", false: "_index"}[ix.unique]
		stmt := "CREATE " + kind + " " + d.Quote(name) + " ON " + d.Quote(t.name) + " (" + strings.Join(q, ", ") + ")"
		if ix.active {
			switch d.Name() {
			case "postgres", "sqlite":
				stmt += " WHERE " + d.Quote("deleted_at") + " IS NULL"
			case "sqlserver":
				stmt += " WHERE " + d.Quote("deleted_at") + " IS NULL"
			}
		}
		if err := s.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// Table collects the columns and indexes of one table.
type Table struct {
	name string
	cols []*Column
	idx  []index
}

type index struct {
	cols   []string
	unique bool
	active bool // only rows not soft deleted
}

// Column is one column. Chain modifiers: t.String("email").Unique().Nullable().
type Column struct {
	t        *Table
	name     string
	spec     database.ColumnSpec
	nullable bool
	def      *string
	ref      string
	refCol   string
	onDelete string
	onUpdate string
}

func (t *Table) add(name string, spec database.ColumnSpec) *Column {
	c := &Column{t: t, name: name, spec: spec}
	t.cols = append(t.cols, c)
	return c
}

// ID adds an auto-increment primary key named id.
func (t *Table) ID() *Column { return t.add("id", database.ColumnSpec{Kind: "id"}) }

// String adds a VARCHAR column. Length defaults to 255.
func (t *Table) String(name string, length ...int) *Column {
	n := 255
	if len(length) > 0 {
		n = length[0]
	}
	return t.add(name, database.ColumnSpec{Kind: "string", Length: n})
}

// Text adds a long text column.
func (t *Table) Text(name string) *Column { return t.add(name, database.ColumnSpec{Kind: "text"}) }

// Integer adds an INT column.
func (t *Table) Integer(name string) *Column { return t.add(name, database.ColumnSpec{Kind: "int"}) }

// BigInteger adds a BIGINT column. Use it for money stored in rupiah.
func (t *Table) BigInteger(name string) *Column {
	return t.add(name, database.ColumnSpec{Kind: "bigint"})
}

// Boolean adds a true/false column.
func (t *Table) Boolean(name string) *Column { return t.add(name, database.ColumnSpec{Kind: "bool"}) }

// Decimal adds an exact number column, for example Decimal("price", 12, 2).
func (t *Table) Decimal(name string, precision, scale int) *Column {
	return t.add(name, database.ColumnSpec{Kind: "decimal", Precision: precision, Scale: scale})
}

// Float adds a floating point column. Do not use it for money.
func (t *Table) Float(name string) *Column { return t.add(name, database.ColumnSpec{Kind: "float"}) }

// Date adds a date column.
func (t *Table) Date(name string) *Column { return t.add(name, database.ColumnSpec{Kind: "date"}) }

// DateTime adds a date and time column, stored in UTC.
func (t *Table) DateTime(name string) *Column {
	return t.add(name, database.ColumnSpec{Kind: "datetime"})
}

// JSON adds a JSON column (JSONB on PostgreSQL).
func (t *Table) JSON(name string) *Column { return t.add(name, database.ColumnSpec{Kind: "json"}) }

// UUID adds a UUID column.
func (t *Table) UUID(name string) *Column { return t.add(name, database.ColumnSpec{Kind: "uuid"}) }

// ForeignID adds a BIGINT column for a relation, for example category_id.
// Add .Constrained() to make it a real foreign key.
func (t *Table) ForeignID(name string) *Column {
	return t.add(name, database.ColumnSpec{Kind: "foreign"})
}

// TenantID adds a numeric tenant_id column with an index, for models that
// embed database.BelongsToTenant. Put it in your unique indexes too, for
// example t.Unique("tenant_id", "sku"), so each tenant has its own keys.
func (t *Table) TenantID() *Column {
	c := t.BigInteger("tenant_id")
	t.Index("tenant_id")
	return c
}

// TenantKey adds a text tenant_id column (64 characters) with an index, for
// models that embed database.BelongsToTenantKey.
func (t *Table) TenantKey() *Column {
	c := t.String("tenant_id", 64)
	t.Index("tenant_id")
	return c
}

// Timestamps adds created_at and updated_at.
func (t *Table) Timestamps() {
	t.DateTime("created_at").Nullable()
	t.DateTime("updated_at").Nullable()
}

// SoftDeletes adds deleted_at with an index, for database.SoftDeletes models.
func (t *Table) SoftDeletes() {
	t.DateTime("deleted_at").Nullable()
	t.Index("deleted_at")
}

// Index adds an index on one or more columns.
func (t *Table) Index(cols ...string) { t.idx = append(t.idx, index{cols: cols}) }

// Unique adds a unique index on one or more columns.
func (t *Table) Unique(cols ...string) { t.idx = append(t.idx, index{cols: cols, unique: true}) }

// UniqueActive adds a unique index that ignores soft deleted rows, so a
// deleted email can be used again. PostgreSQL, SQLite and SQL Server support
// this; on MySQL and MariaDB it is a normal unique index.
func (t *Table) UniqueActive(cols ...string) {
	t.idx = append(t.idx, index{cols: cols, unique: true, active: true})
}

// Nullable lets the column be empty (NULL).
func (c *Column) Nullable() *Column { c.nullable = true; return c }

// Default sets the value used when none is given. Numbers, booleans and text.
func (c *Column) Default(v any) *Column {
	var s string
	switch x := v.(type) {
	case bool:
		s = "0"
		if x {
			s = "1"
		}
		if c.spec.Kind == "bool" {
			s = map[bool]string{true: "TRUE", false: "FALSE"}[x]
		}
	case int, int64, int32, float64, float32:
		s = fmt.Sprint(x)
	case string:
		s = "'" + strings.ReplaceAll(x, "'", "''") + "'"
	default:
		s = "'" + strings.ReplaceAll(fmt.Sprint(x), "'", "''") + "'"
	}
	c.def = &s
	return c
}

// Unique adds a unique index on this column.
func (c *Column) Unique() *Column { c.t.Unique(c.name); return c }

// Index adds an index on this column.
func (c *Column) Index() *Column { c.t.Index(c.name); return c }

// Constrained makes the column a real foreign key. Without a table name,
// category_id points to categories.id.
func (c *Column) Constrained(table ...string) *Column {
	if len(table) > 0 {
		c.ref = table[0]
	} else {
		c.ref = pluralOf(strings.TrimSuffix(c.name, "_id"))
	}
	c.refCol = "id"
	c.t.Index(c.name)
	return c
}

// References points the foreign key at another column, for example "code".
func (c *Column) References(col string) *Column { c.refCol = col; return c }

// OnDelete sets what happens when the parent row is deleted:
// cascade, restrict, set null or no action.
func (c *Column) OnDelete(action string) *Column { c.onDelete = action; return c }

// OnUpdate sets what happens when the parent id changes.
func (c *Column) OnUpdate(action string) *Column { c.onUpdate = action; return c }

func (c *Column) sql(d database.Dialect) string {
	s := d.Quote(c.name) + " " + d.ColumnType(c.spec)
	if c.spec.Kind == "id" {
		return s
	}
	if c.spec.Kind == "bool" && d.Name() != "postgres" && c.def != nil {
		*c.def = map[string]string{"TRUE": "1", "FALSE": "0"}[*c.def]
	}
	if !c.nullable {
		s += " NOT NULL"
	}
	if c.def != nil {
		s += " DEFAULT " + *c.def
	}
	return s
}

var actions = map[string]string{"cascade": "CASCADE", "restrict": "RESTRICT", "set null": "SET NULL", "no action": "NO ACTION"}

func (c *Column) fkSQL(d database.Dialect, inline bool) string {
	s := " REFERENCES " + d.Quote(c.ref) + " (" + d.Quote(c.refCol) + ")"
	if a, ok := actions[strings.ToLower(c.onDelete)]; ok {
		s += " ON DELETE " + a
	}
	if a, ok := actions[strings.ToLower(c.onUpdate)]; ok {
		s += " ON UPDATE " + a
	}
	if inline {
		return s
	}
	name := c.t.name + "_" + c.name + "_foreign"
	return "CONSTRAINT " + d.Quote(name) + " FOREIGN KEY (" + d.Quote(c.name) + ")" + s
}

func pluralOf(s string) string {
	switch {
	case strings.HasSuffix(s, "y") && len(s) > 1 && !strings.ContainsRune("aeiou", rune(s[len(s)-2])):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}
	return s + "s"
}
