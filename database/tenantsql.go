package database

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/tenant"
)

// Raw SQL is never scoped by itself. TenantQuery and TenantExec are Query and
// Exec for tables with a tenant_id column: every {tenant} mark in the SQL gets
// the tenant of ctx as a bound value, and the call fails with ARV-DB-017
// without a tenant or ARV-DB-025 without a mark.
//
//	rows, err := db.TenantQuery(ctx,
//	    "SELECT id, total FROM invoices WHERE tenant_id = {tenant} AND total > ?", 1000)
//
// They put the right value in place; writing the right condition (in every
// SELECT, JOIN and subquery) is still the job of the SQL.
func (db *DB) TenantQuery(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	query, args, err := db.tenantSQL(ctx, query, args)
	if err != nil {
		return nil, err
	}
	return db.Query(ctx, query, args...)
}

// TenantExec is Exec with {tenant} marks; see TenantQuery.
func (db *DB) TenantExec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	query, args, err := db.tenantSQL(ctx, query, args)
	if err != nil {
		return nil, err
	}
	return db.Exec(ctx, query, args...)
}

const tenantMark = "{tenant}"

// tenantSQL turns {tenant} marks outside quotes and comments into ? marks and
// puts the tenant in the matching places of args.
func (db *DB) tenantSQL(ctx context.Context, query string, args []any) (string, []any, error) {
	id, ok := tenant.ID(ctx)
	if !ok {
		return "", nil, errs.New("ARV-DB-017", "raw SQL")
	}
	var b strings.Builder
	var out []any
	marked, used := false, 0
	var until string // the end of the quote or comment we are inside
	for i := 0; i < len(query); i++ {
		ch := query[i]
		if until != "" {
			if strings.HasPrefix(query[i:], until) {
				b.WriteString(until)
				i += len(until) - 1
				until = ""
				continue
			}
			b.WriteByte(ch)
			continue
		}
		switch {
		case ch == '\'' || ch == '"' || ch == '`':
			until = string(ch)
		case ch == '[':
			until = "]"
		case strings.HasPrefix(query[i:], "--"):
			until = "\n"
		case strings.HasPrefix(query[i:], "/*"):
			until = "*/"
		case ch == '?' && used < len(args):
			out = append(out, args[used])
			used++
		case strings.HasPrefix(query[i:], tenantMark):
			out = append(out, id)
			b.WriteByte('?')
			i += len(tenantMark) - 1
			marked = true
			continue
		}
		b.WriteByte(ch)
	}
	if !marked {
		return "", nil, errs.New("ARV-DB-025")
	}
	return b.String(), append(out, args[used:]...), nil
}
