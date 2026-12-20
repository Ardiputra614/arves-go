package database

import (
	"fmt"
	"strings"
)

// Dialect holds what differs between databases: placeholders, quoting,
// parameter limits, upsert syntax and column types. Add support for another
// database by implementing it and calling RegisterDialect.
type Dialect interface {
	Name() string
	// Placeholder returns the n-th bind marker, counted from 1.
	Placeholder(n int) string
	// Quote wraps an identifier, for example "name" or `name`.
	Quote(ident string) string
	// MaxParams is the most bind values one statement may carry.
	MaxParams() int
	// Returning reports whether INSERT ... RETURNING id works.
	Returning() bool
	// Upsert builds the tail that turns an INSERT into an upsert.
	// Upsert gives the ON CONFLICT part. active is true for soft delete
	// models, whose unique indexes skip deleted rows (UniqueActive).
	Upsert(unique, update []string, active bool) string
	// ColumnType maps a portable type to this database's type.
	ColumnType(c ColumnSpec) string
	// Limit builds LIMIT/OFFSET (or the equivalent). orderBy tells whether the
	// query already has ORDER BY, which SQL Server needs for OFFSET.
	Limit(limit, offset int, orderBy bool) string
}

// ColumnSpec describes a column in a portable way. The migrate package fills it.
type ColumnSpec struct {
	Kind      string // id, string, text, int, bigint, bool, decimal, float, date, datetime, json, uuid, foreign
	Length    int
	Precision int
	Scale     int
}

var dialects = map[string]Dialect{}

// RegisterDialect makes a dialect available by name, for DB_CONNECTION.
func RegisterDialect(names []string, d Dialect) {
	for _, n := range names {
		dialects[n] = d
	}
}

// DialectFor returns the dialect for a connection name such as "postgres".
func DialectFor(name string) (Dialect, bool) {
	d, ok := dialects[strings.ToLower(name)]
	return d, ok
}

func init() {
	RegisterDialect([]string{"sqlite", "sqlite3"}, sqlite{})
	RegisterDialect([]string{"postgres", "pgsql", "postgresql"}, postgres{})
	RegisterDialect([]string{"mysql"}, mysql{name: "mysql"})
	RegisterDialect([]string{"mariadb"}, mysql{name: "mariadb"})
	RegisterDialect([]string{"sqlserver", "mssql"}, sqlserver{})
}

func quoteWith(open, close, ident string) string {
	parts := strings.Split(ident, ".")
	for i, p := range parts {
		if p != "*" {
			parts[i] = open + strings.ReplaceAll(p, close, close+close) + close
		}
	}
	return strings.Join(parts, ".")
}

func limitOffset(limit, offset int) string {
	s := ""
	if limit > 0 {
		s += fmt.Sprintf(" LIMIT %d", limit)
	}
	if offset > 0 {
		if limit <= 0 {
			s += " LIMIT -1"
		}
		s += fmt.Sprintf(" OFFSET %d", offset)
	}
	return s
}

func onConflict(q func(string) string, unique, update []string, active bool) string {
	cols := make([]string, len(unique))
	for i, c := range unique {
		cols[i] = q(c)
	}
	target := " ON CONFLICT (" + strings.Join(cols, ", ") + ")"
	if active {
		target += " WHERE " + q("deleted_at") + " IS NULL"
	}
	if len(update) == 0 {
		return target + " DO NOTHING"
	}
	sets := make([]string, len(update))
	for i, c := range update {
		sets[i] = q(c) + " = excluded." + q(c)
	}
	return target + " DO UPDATE SET " + strings.Join(sets, ", ")
}

// ---- SQLite ----

type sqlite struct{}

func (sqlite) Name() string                                { return "sqlite" }
func (sqlite) Placeholder(int) string                      { return "?" }
func (sqlite) Quote(s string) string                       { return quoteWith(`"`, `"`, s) }
func (sqlite) MaxParams() int                              { return 999 }
func (sqlite) Returning() bool                             { return true }
func (sqlite) Limit(l, o int, _ bool) string               { return limitOffset(l, o) }
func (d sqlite) Upsert(u, up []string, active bool) string { return onConflict(d.Quote, u, up, active) }
func (sqlite) ColumnType(c ColumnSpec) string {
	switch c.Kind {
	case "id":
		return "INTEGER PRIMARY KEY AUTOINCREMENT"
	case "string", "text", "json", "uuid":
		return "TEXT"
	case "int", "bigint", "foreign", "bool":
		return "INTEGER"
	case "decimal":
		return "NUMERIC"
	case "float":
		return "REAL"
	case "date", "datetime":
		return "DATETIME"
	}
	return "TEXT"
}

// ---- PostgreSQL ----

type postgres struct{}

func (postgres) Name() string             { return "postgres" }
func (postgres) Placeholder(n int) string { return fmt.Sprintf("$%d", n) }
func (postgres) Quote(s string) string    { return quoteWith(`"`, `"`, s) }
func (postgres) MaxParams() int           { return 65535 }
func (postgres) Returning() bool          { return true }
func (postgres) Limit(l, o int, _ bool) string {
	// PostgreSQL refuses "LIMIT -1"; OFFSET may stand on its own there.
	s := ""
	if l > 0 {
		s += fmt.Sprintf(" LIMIT %d", l)
	}
	if o > 0 {
		s += fmt.Sprintf(" OFFSET %d", o)
	}
	return s
}
func (d postgres) Upsert(u, up []string, active bool) string {
	return onConflict(d.Quote, u, up, active)
}
func (postgres) ColumnType(c ColumnSpec) string {
	switch c.Kind {
	case "id":
		return "BIGSERIAL PRIMARY KEY"
	case "string":
		return fmt.Sprintf("VARCHAR(%d)", orInt(c.Length, 255))
	case "text":
		return "TEXT"
	case "int":
		return "INTEGER"
	case "bigint", "foreign":
		return "BIGINT"
	case "bool":
		return "BOOLEAN"
	case "decimal":
		return fmt.Sprintf("NUMERIC(%d,%d)", orInt(c.Precision, 12), c.Scale)
	case "float":
		return "DOUBLE PRECISION"
	case "date":
		return "DATE"
	case "datetime":
		return "TIMESTAMPTZ"
	case "json":
		return "JSONB"
	case "uuid":
		return "UUID"
	}
	return "TEXT"
}

// ---- MySQL and MariaDB ----

type mysql struct{ name string }

func (d mysql) Name() string         { return d.name }
func (mysql) Placeholder(int) string { return "?" }
func (mysql) Quote(s string) string  { return quoteWith("`", "`", s) }
func (mysql) MaxParams() int         { return 65535 }
func (d mysql) Returning() bool      { return d.name == "mariadb" }
func (mysql) Limit(l, o int, _ bool) string {
	if o > 0 && l <= 0 {
		return fmt.Sprintf(" LIMIT 18446744073709551615 OFFSET %d", o)
	}
	return limitOffset(l, o)
}
func (d mysql) Upsert(u, up []string, _ bool) string {
	if len(up) == 0 {
		up = u[:1] // no-op update keeps the row
	}
	sets := make([]string, len(up))
	for i, c := range up {
		sets[i] = d.Quote(c) + " = VALUES(" + d.Quote(c) + ")"
	}
	return " ON DUPLICATE KEY UPDATE " + strings.Join(sets, ", ")
}
func (mysql) ColumnType(c ColumnSpec) string {
	switch c.Kind {
	case "id":
		return "BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY"
	case "string":
		return fmt.Sprintf("VARCHAR(%d)", orInt(c.Length, 255))
	case "text":
		return "TEXT"
	case "int":
		return "INT"
	case "bigint":
		return "BIGINT"
	case "foreign":
		return "BIGINT UNSIGNED"
	case "bool":
		return "TINYINT(1)"
	case "decimal":
		return fmt.Sprintf("DECIMAL(%d,%d)", orInt(c.Precision, 12), c.Scale)
	case "float":
		return "DOUBLE"
	case "date":
		return "DATE"
	case "datetime":
		return "DATETIME(6)"
	case "json":
		return "JSON"
	case "uuid":
		return "CHAR(36)"
	}
	return "TEXT"
}

// ---- SQL Server (optional driver) ----

type sqlserver struct{}

func (sqlserver) Name() string             { return "sqlserver" }
func (sqlserver) Placeholder(n int) string { return fmt.Sprintf("@p%d", n) }
func (sqlserver) Quote(s string) string    { return quoteWith("[", "]", s) }
func (sqlserver) MaxParams() int           { return 2000 } // 2100 is the server limit; sp_executesql uses some
func (sqlserver) Returning() bool          { return false }
func (sqlserver) Limit(l, o int, ordered bool) string {
	if l <= 0 && o <= 0 {
		return ""
	}
	s := ""
	if !ordered {
		s = " ORDER BY (SELECT NULL)"
	}
	s += fmt.Sprintf(" OFFSET %d ROWS", o)
	if l > 0 {
		s += fmt.Sprintf(" FETCH NEXT %d ROWS ONLY", l)
	}
	return s
}

// Upsert is not one clause in SQL Server; the query builder uses MERGE instead.
func (sqlserver) Upsert(u, up []string, _ bool) string { return "" }
func (sqlserver) ColumnType(c ColumnSpec) string {
	switch c.Kind {
	case "id":
		return "BIGINT IDENTITY(1,1) PRIMARY KEY"
	case "string":
		return fmt.Sprintf("NVARCHAR(%d)", orInt(c.Length, 255))
	case "text", "json":
		return "NVARCHAR(MAX)"
	case "int":
		return "INT"
	case "bigint", "foreign":
		return "BIGINT"
	case "bool":
		return "BIT"
	case "decimal":
		return fmt.Sprintf("DECIMAL(%d,%d)", orInt(c.Precision, 12), c.Scale)
	case "float":
		return "FLOAT"
	case "date":
		return "DATE"
	case "datetime":
		return "DATETIMEOFFSET"
	case "uuid":
		return "UNIQUEIDENTIFIER"
	}
	return "NVARCHAR(MAX)"
}

func orInt(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}
