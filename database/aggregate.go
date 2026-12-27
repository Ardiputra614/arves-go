package database

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/errs"
)

// Sum adds up a column over the matching rows; no rows give 0. Money in
// DECIMAL columns is added by the database, so nothing is rounded there.
func (q *Query[T]) Sum(ctx context.Context, col string) (float64, error) {
	return q.aggregate(ctx, "SUM", col)
}

// Avg is the average of a column; no rows give 0.
func (q *Query[T]) Avg(ctx context.Context, col string) (float64, error) {
	return q.aggregate(ctx, "AVG", col)
}

// Min is the smallest number in a column; no rows give 0.
func (q *Query[T]) Min(ctx context.Context, col string) (float64, error) {
	return q.aggregate(ctx, "MIN", col)
}

// Max is the largest number in a column; no rows give 0.
func (q *Query[T]) Max(ctx context.Context, col string) (float64, error) {
	return q.aggregate(ctx, "MAX", col)
}

func (q *Query[T]) aggregate(ctx context.Context, fn, col string) (float64, error) {
	q, err := q.scoped(ctx, strings.ToLower(fn))
	if err != nil {
		return 0, err
	}
	name := q.col(col)
	if q.err != nil {
		return 0, q.err
	}
	if fn == "AVG" { // SQL Server averages whole numbers to a whole number
		name = "1.0 * " + name
	}
	where, args := q.whereSQL()
	rows, err := q.db.Query(ctx, rebind(q.db.Dialect, "SELECT "+fn+"("+name+") FROM "+q.db.Dialect.Quote(q.m.table)+where), args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var v sql.NullString // DECIMAL comes back as text on some drivers
	if rows.Next() {
		if err := rows.Scan(&v); err != nil {
			return 0, err
		}
	}
	if err := rows.Err(); err != nil || !v.Valid {
		return 0, err
	}
	return strconv.ParseFloat(v.String, 64)
}

// CountBy counts the matching rows for each value of a column, for example
// orders per status.
func (q *Query[T]) CountBy(ctx context.Context, col string) (map[string]int64, error) {
	q, err := q.scoped(ctx, "count")
	if err != nil {
		return nil, err
	}
	name := q.col(col)
	if q.err != nil {
		return nil, q.err
	}
	where, args := q.whereSQL()
	rows, err := q.db.Query(ctx, rebind(q.db.Dialect, "SELECT "+name+", COUNT(*) FROM "+q.db.Dialect.Quote(q.m.table)+where+" GROUP BY "+name), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var v sql.NullString
		var n int64
		if err := rows.Scan(&v, &n); err != nil {
			return nil, err
		}
		out[v.String] += n
	}
	return out, rows.Err()
}

// Increment adds by (negative to subtract) to a number column of every
// matching row, inside the database, so two requests at the same time never
// lose a change. Add a condition to guard a limit and check how many rows
// changed:
//
//	n, err := database.For[Voucher](db).Where("id", id).Where("quota", ">", 0).Increment(ctx, "quota", -1)
//	if n == 0 { /* sold out */ }
func (q *Query[T]) Increment(ctx context.Context, col string, by any) (int64, error) {
	q, err := q.scoped(ctx, "update")
	if err != nil {
		return 0, err
	}
	if q.movesTenant(map[string]any{col: by}) {
		return 0, errs.New("ARV-DB-018", q.m.typ.Name())
	}
	name := q.col(col)
	if q.err != nil {
		return 0, q.err
	}
	set, args := name+" = "+name+" + ?", []any{by}
	if q.m.updated != nil {
		set += ", " + q.col("updated_at") + " = ?"
		args = append(args, time.Now().UTC())
	}
	n, err := q.execWhere(ctx, "UPDATE "+q.db.Dialect.Quote(q.m.table)+" SET "+set, args)
	if err == nil && n > 0 && !q.quiet {
		q.db.changed(ctx, Change{Table: q.m.table, Action: "updated", Count: n})
	}
	return n, err
}
