package database

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/errs"
)

// Query builds and runs SQL for model T. Every value is sent as a bound
// parameter, and column names are checked, so user input cannot change the SQL.
//
//	products, err := database.For[Product](db).
//	    Where("price", ">", 10000).
//	    With("Category").
//	    OrderBy("name").
//	    Get(ctx)
type Query[T any] struct {
	db      *DB
	m       *meta
	wheres  []string
	args    []any
	orders  []string
	cols    []string
	limit   int
	offset  int
	with    []string
	trashed int // 0 hide deleted, 1 with deleted, 2 only deleted
	err     error
	quiet   bool // Delete and Restore report their own change

	noTenant    bool   // WithoutTenant was called
	tenantCond  string // the tenant condition, once scoped
	tenantVal   any
	crossReason string // what WithoutTenant was given, for the audit trail
	audited     bool   // the cross-tenant audit already ran for this call
}

// For starts a query for model T on db.
func For[T any](db *DB) *Query[T] {
	var zero T
	return &Query[T]{db: db, m: metaOf(reflect.TypeOf(zero))}
}

func (q *Query[T]) clone() *Query[T] {
	c := *q
	c.wheres = append([]string{}, q.wheres...)
	c.args = append([]any{}, q.args...)
	c.orders = append([]string{}, q.orders...)
	c.cols = append([]string{}, q.cols...)
	c.with = append([]string{}, q.with...)
	return &c
}

func (q *Query[T]) fail(err error) *Query[T] {
	if q.err == nil {
		q.err = err
	}
	return q
}

func (q *Query[T]) col(name string) string {
	if !validIdent(name) {
		q.fail(errs.New("ARV-DB-006", name))
		return "x"
	}
	return q.db.Dialect.Quote(name)
}

var operators = map[string]bool{"=": true, "!=": true, "<>": true, "<": true, "<=": true, ">": true, ">=": true, "like": true, "not like": true}

// Where adds a condition. Where("status", "aktif") or Where("price", ">", 100).
func (q *Query[T]) Where(col string, args ...any) *Query[T] { return q.where("AND", col, args) }

// OrWhere adds a condition joined with OR.
func (q *Query[T]) OrWhere(col string, args ...any) *Query[T] { return q.where("OR", col, args) }

// Grouped puts the conditions so far in parentheses, so that a condition
// added after it narrows all of them. Use it on a query that may hold OrWhere
// before adding your own conditions:
//
//	q.Where("shop", 1).OrWhere("shop", 2).Grouped().Where("id", id)
//	// WHERE (shop = 1 OR shop = 2) AND id = ?
func (q *Query[T]) Grouped() *Query[T] {
	c := q.clone()
	if len(c.wheres) > 1 {
		c.wheres = []string{"(" + strings.Join(c.wheres, " ") + ")"}
	}
	return c
}

func (q *Query[T]) where(join, col string, args []any) *Query[T] {
	c := q.clone()
	op, val := "=", any(nil)
	switch len(args) {
	case 1:
		val = args[0]
	case 2:
		s, _ := args[0].(string)
		op = strings.ToLower(s)
		val = args[1]
	default:
		return c.fail(errs.New("ARV-DB-007", col))
	}
	if !operators[op] {
		return c.fail(errs.New("ARV-DB-008", op))
	}
	if val == nil {
		// "= NULL" is never true in SQL; mean what the code says.
		switch op {
		case "=":
			c.add(join, c.col(col)+" IS NULL")
			return c
		case "!=", "<>":
			c.add(join, c.col(col)+" IS NOT NULL")
			return c
		}
	}
	c.add(join, c.col(col)+" "+strings.ToUpper(op)+" ?", val)
	return c
}

func (q *Query[T]) add(join, cond string, args ...any) {
	if len(q.wheres) > 0 {
		cond = join + " " + cond
	}
	q.wheres = append(q.wheres, cond)
	q.args = append(q.args, args...)
}

// WhereIn keeps rows whose column is one of values.
func (q *Query[T]) WhereIn(col string, values ...any) *Query[T] {
	c := q.clone()
	if len(values) == 0 {
		c.add("AND", "1 = 0")
		return c
	}
	c.add("AND", c.col(col)+" IN ("+marks(len(values))+")", values...)
	return c
}

// WhereNull keeps rows where the column is empty (NULL).
func (q *Query[T]) WhereNull(col string) *Query[T] {
	c := q.clone()
	c.add("AND", c.col(col)+" IS NULL")
	return c
}

// WhereNotNull keeps rows where the column has a value.
func (q *Query[T]) WhereNotNull(col string) *Query[T] {
	c := q.clone()
	c.add("AND", c.col(col)+" IS NOT NULL")
	return c
}

// WhereContains keeps rows where any of cols contains text, for search
// boxes. It ignores upper and lower case on every database (PostgreSQL's
// LIKE alone does not), and % _ and [ in text match themselves:
//
//	q.WhereContains(c.Query("q"), "name", "sku")
func (q *Query[T]) WhereContains(text string, cols ...string) *Query[T] {
	c := q.clone()
	if len(cols) == 0 {
		return c
	}
	conds := make([]string, len(cols))
	args := make([]any, len(cols))
	for i, col := range cols {
		conds[i] = "LOWER(" + c.col(col) + ") LIKE ? ESCAPE '!'"
		args[i] = "%" + EscapeLike(strings.ToLower(text)) + "%"
	}
	c.add("AND", "("+strings.Join(conds, " OR ")+")", args...)
	return c
}

// EscapeLike makes % _ and [ in s match themselves in a LIKE pattern that
// ends with ESCAPE '!'. "!" works the same on SQLite, PostgreSQL, MySQL and
// SQL Server, while a backslash does not.
func EscapeLike(s string) string {
	return likeEscaper.Replace(s)
}

var likeEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_", "[", "![")

// WhereRaw adds a hand-written condition. Put values in args with ? marks,
// never inside the text: cond is sent to the database as it is, so text
// from a request (a search box, a sort field) must never be part of it.
// Column names from users belong in Where or OrderBy, which check them.
//
// cond must be one complete condition: parentheses must balance, and
// comments (-- or /*) and ";" are refused outside quotes, so a raw
// condition can never close the query's own parentheses and escape the
// tenant or soft delete scope that is added after it.
func (q *Query[T]) WhereRaw(cond string, args ...any) *Query[T] {
	c := q.clone()
	if n := q.db.Dialect.Name(); !rawCondOK(cond, n == "mysql" || n == "mariadb") {
		return c.fail(errs.New("ARV-DB-020", cond))
	}
	c.add("AND", "("+cond+")", args...)
	return c
}

// rawCondOK reports whether cond is one self-contained condition: balanced
// parentheses, closed quotes, and no comment or statement break outside
// quotes.
func rawCondOK(cond string, hashComments bool) bool {
	depth := 0
	var quote byte // the quote we are inside, or 0
	for i := 0; i < len(cond); i++ {
		ch := cond[i]
		if quote != 0 {
			if ch == quote {
				if i+1 < len(cond) && cond[i+1] == quote { // '' inside a string
					i++
					continue
				}
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '[':
			quote = ']'
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		case ';', 0:
			return false
		case '-':
			if i+1 < len(cond) && cond[i+1] == '-' {
				return false
			}
		case '/':
			if i+1 < len(cond) && cond[i+1] == '*' {
				return false
			}
		case '#': // a comment in MySQL, an operator in PostgreSQL
			if hashComments {
				return false
			}
		}
	}
	return depth == 0 && quote == 0
}

// Select limits the columns read. Each name must be a plain column name.
func (q *Query[T]) Select(cols ...string) *Query[T] {
	c := q.clone()
	for _, col := range cols {
		if !validIdent(col) {
			return c.fail(errs.New("ARV-DB-006", col))
		}
	}
	c.cols = append([]string(nil), cols...)
	return c
}

// OrderBy sorts the rows. Use "-name" or OrderBy("name", "desc") for descending.
func (q *Query[T]) OrderBy(col string, dir ...string) *Query[T] {
	c := q.clone()
	d := "ASC"
	if strings.HasPrefix(col, "-") {
		col, d = col[1:], "DESC"
	}
	if len(dir) > 0 && strings.EqualFold(dir[0], "desc") {
		d = "DESC"
	}
	c.orders = append(c.orders, c.col(col)+" "+d)
	return c
}

// Limit reads at most n rows.
func (q *Query[T]) Limit(n int) *Query[T] { c := q.clone(); c.limit = max(n, 0); return c }

// Offset skips n rows.
func (q *Query[T]) Offset(n int) *Query[T] { c := q.clone(); c.offset = max(n, 0); return c }

// With loads related models in one extra query each, which avoids N+1.
func (q *Query[T]) With(relations ...string) *Query[T] {
	c := q.clone()
	for _, r := range relations {
		if _, ok := c.m.rels[r]; !ok {
			return c.fail(errs.New("ARV-DB-009", r, c.m.typ.Name()))
		}
	}
	c.with = append(c.with, relations...)
	return c
}

// WithTrashed includes soft deleted rows.
func (q *Query[T]) WithTrashed() *Query[T] { c := q.clone(); c.trashed = 1; return c }

// OnlyTrashed reads soft deleted rows only.
func (q *Query[T]) OnlyTrashed() *Query[T] { c := q.clone(); c.trashed = 2; return c }

func (q *Query[T]) whereSQL() (string, []any) {
	conds := strings.Join(q.wheres, " ")
	args := q.args
	var scopes []string
	if q.m.deleted != nil {
		dc := q.db.Dialect.Quote("deleted_at")
		switch q.trashed {
		case 0:
			scopes = append(scopes, dc+" IS NULL")
		case 2:
			scopes = append(scopes, dc+" IS NOT NULL")
		}
	}
	if q.tenantCond != "" {
		// ANDed with everything else in parentheses, so OrWhere can never
		// reach another tenant's rows.
		scopes = append(scopes, q.tenantCond)
		args = append(append([]any{}, q.args...), q.tenantVal)
	}
	if conds != "" && len(scopes) > 0 {
		conds = "(" + conds + ")"
	}
	for _, sc := range scopes {
		if conds == "" {
			conds = sc
		} else {
			conds += " AND " + sc
		}
	}
	if conds == "" {
		return "", args
	}
	return " WHERE " + conds, args
}

func (q *Query[T]) selectSQL(count bool) (string, []any) {
	cols := "*"
	if count {
		cols = "COUNT(*)"
	} else if len(q.cols) > 0 {
		qc := make([]string, len(q.cols))
		for i, c := range q.cols {
			qc[i] = q.col(c)
		}
		cols = strings.Join(qc, ", ")
	}
	where, args := q.whereSQL()
	s := "SELECT " + cols + " FROM " + q.db.Dialect.Quote(q.m.table) + where
	if !count {
		if len(q.orders) > 0 {
			s += " ORDER BY " + strings.Join(q.orders, ", ")
		}
		s += q.db.Dialect.Limit(q.limit, q.offset, len(q.orders) > 0)
	}
	return rebind(q.db.Dialect, s), args
}

// ToSQL shows the SQL and values the query would run, for debugging.
func (q *Query[T]) ToSQL() (string, []any) { return q.selectSQL(false) }

// Get reads all matching rows.
func (q *Query[T]) Get(ctx context.Context) ([]T, error) {
	q, err := q.scoped(ctx, "read")
	if err != nil {
		return nil, err
	}
	s, args := q.selectSQL(false)
	vals, err := scanAll(ctx, q.db, q.m, s, args)
	if err != nil {
		return nil, err
	}
	out := make([]T, len(vals))
	for i, v := range vals {
		out[i] = v.Interface().(T)
	}
	if len(q.with) > 0 && len(out) > 0 {
		rv := reflect.ValueOf(out)
		for _, name := range q.with {
			r := q.m.rels[name]
			// a tenant model loaded from a parent that has no tenant was not
			// audited by the parent's query
			if child := metaOf(r.target); q.noTenant && q.m.tenant == nil && child.tenant != nil {
				if err := q.db.crossTenant(ctx, child.table, "read", q.crossReason); err != nil {
					return nil, err
				}
			}
			if err := loadRelation(ctx, q.db, q.m, r, rv, q.noTenant); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// First reads the first matching row, or ARV-DB-404 when there is none.
func (q *Query[T]) First(ctx context.Context) (T, error) {
	var zero T
	rows, err := q.Limit(1).Get(ctx)
	if err != nil {
		return zero, err
	}
	if len(rows) == 0 {
		return zero, errs.New("ARV-DB-404", q.m.typ.Name())
	}
	return rows[0], nil
}

// Find reads the row with this id.
func (q *Query[T]) Find(ctx context.Context, id any) (T, error) {
	return q.Where("id", id).First(ctx)
}

// IsNotFound reports whether err means no row matched.
func IsNotFound(err error) bool {
	e, ok := errs.As(err)
	return ok && e.Code == "ARV-DB-404"
}

// Count returns how many rows match.
func (q *Query[T]) Count(ctx context.Context) (int64, error) {
	q, err := q.scoped(ctx, "count")
	if err != nil {
		return 0, err
	}
	s, args := q.selectSQL(true)
	rows, err := q.db.Query(ctx, s, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var n int64
	if rows.Next() {
		err = rows.Scan(&n)
	}
	return n, err
}

// Exists reports whether any row matches.
func (q *Query[T]) Exists(ctx context.Context) (bool, error) {
	n, err := q.Count(ctx)
	return n > 0, err
}

// Page is one page of results with the numbers a pager needs.
type Page[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PerPage  int   `json:"per_page"`
	Total    int64 `json:"total"`
	LastPage int   `json:"last_page"`
}

// Paginate reads one page. page starts at 1.
func (q *Query[T]) Paginate(ctx context.Context, page, perPage int) (Page[T], error) {
	if perPage < 1 || perPage > 500 {
		perPage = 20
	}
	// page comes from the URL; keep the offset from overflowing.
	page = min(max(page, 1), math.MaxInt32/perPage)
	total, err := q.Count(ctx)
	if err != nil {
		return Page[T]{}, err
	}
	items, err := q.Limit(perPage).Offset((page - 1) * perPage).Get(ctx)
	last := int((total + int64(perPage) - 1) / int64(perPage))
	return Page[T]{Items: items, Page: page, PerPage: perPage, Total: total, LastPage: max(last, 1)}, err
}

// CursorPaginate reads up to limit rows with id greater than after, ordered by
// id. It stays fast on big tables because it never counts or skips rows.
// next is 0 when there are no more rows.
func (q *Query[T]) CursorPaginate(ctx context.Context, after int64, limit int) (items []T, next int64, err error) {
	if limit < 1 || limit > 500 {
		limit = 20
	}
	c := q.clone()
	c.orders = nil
	items, err = c.Where("id", ">", after).OrderBy("id").Limit(limit + 1).Get(ctx)
	if err != nil || len(items) <= limit {
		return items, 0, err
	}
	items = items[:limit]
	return items, idOf(q.m, reflect.ValueOf(items[limit-1])), nil
}

// Chunk reads matching rows size at a time and calls fn for each batch,
// so memory stays small on large tables. Return an error from fn to stop.
func (q *Query[T]) Chunk(ctx context.Context, size int, fn func([]T) error) error {
	var after int64
	for {
		items, next, err := q.CursorPaginate(ctx, after, size)
		if err != nil {
			return err
		}
		if len(items) > 0 {
			if err := fn(items); err != nil {
				return err
			}
		}
		if next == 0 {
			return nil
		}
		after = next
	}
}

// ---- writes ----

func (q *Query[T]) writable() []column {
	var out []column
	for _, c := range q.m.cols {
		if c.name != "id" {
			out = append(out, c)
		}
	}
	return out
}

func stamp(m *meta, v reflect.Value, now time.Time, create bool) {
	if create && m.created != nil {
		if f := v.FieldByIndex(m.created); f.Interface().(time.Time).IsZero() {
			f.Set(reflect.ValueOf(now))
		}
	}
	if m.updated != nil {
		v.FieldByIndex(m.updated).Set(reflect.ValueOf(now))
	}
}

// Create inserts one row and fills its ID and timestamps.
func (q *Query[T]) Create(ctx context.Context, row *T) error {
	if q.err != nil {
		return q.err
	}
	if err := q.auditCross(ctx, "create"); err != nil {
		return err
	}
	v := reflect.ValueOf(row).Elem()
	if err := q.stampTenant(ctx, v); err != nil {
		return err
	}
	stamp(q.m, v, time.Now().UTC(), true)
	cols := q.writable()
	names := make([]string, len(cols))
	args := make([]any, len(cols))
	for i, c := range cols {
		names[i] = q.db.Dialect.Quote(c.name)
		args[i] = v.FieldByIndex(c.index).Interface()
	}
	d := q.db.Dialect
	s := "INSERT INTO " + d.Quote(q.m.table) + " (" + strings.Join(names, ", ") + ")"
	hasPK := q.m.pk != nil
	if hasPK && d.Name() == "sqlserver" {
		s += " OUTPUT INSERTED." + d.Quote("id")
	}
	s += " VALUES (" + marks(len(cols)) + ")"
	if hasPK && d.Returning() {
		s += " RETURNING " + d.Quote("id")
	}
	s = rebind(d, s)
	if hasPK && (d.Returning() || d.Name() == "sqlserver") {
		rows, err := q.db.Query(ctx, s, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		var id int64
		if rows.Next() {
			if err := rows.Scan(&id); err != nil {
				return err
			}
		}
		v.FieldByIndex(q.m.pk).SetInt(id)
		if err := rows.Err(); err != nil {
			return err
		}
		q.db.changed(ctx, Change{Table: q.m.table, Action: "created", IDs: []int64{id}, Count: 1})
		return nil
	}
	res, err := q.db.Exec(ctx, s, args...)
	if err != nil {
		return err
	}
	c := Change{Table: q.m.table, Action: "created", Count: 1}
	if hasPK {
		if id, err := res.LastInsertId(); err == nil {
			v.FieldByIndex(q.m.pk).SetInt(id)
			c.IDs = []int64{id}
		}
	}
	q.db.changed(ctx, c)
	return nil
}

// CreateMany inserts many rows with as few queries as possible. Rows are split
// into batches that fit the database's limit on bound values, and all batches
// run in one transaction, so either every row is saved or none is.
// IDs are not filled in; read the rows again if you need them.
func (q *Query[T]) CreateMany(ctx context.Context, rows []T) (int64, error) {
	return q.insertMany(ctx, rows, nil, nil, false)
}

// Upsert inserts rows, or updates them when a row with the same unique columns
// exists. update lists the columns to overwrite; empty means keep existing rows.
func (q *Query[T]) Upsert(ctx context.Context, rows []T, unique, update []string) (int64, error) {
	if len(unique) == 0 {
		return 0, errs.New("ARV-DB-010")
	}
	for _, c := range append(append([]string{}, unique...), update...) {
		q.col(c)
	}
	if update == nil {
		update = []string{}
	}
	if q.m.tenant != nil && !q.noTenant && !slices.Contains(unique, "tenant_id") {
		// Without tenant_id in the key, a row of another tenant with the same
		// key would be overwritten.
		return 0, errs.New("ARV-DB-019", q.m.typ.Name())
	}
	if q.m.tenant != nil && !q.noTenant && slices.ContainsFunc(update, func(c string) bool { return strings.EqualFold(c, "tenant_id") }) {
		return 0, errs.New("ARV-DB-018", q.m.typ.Name())
	}
	return q.insertMany(ctx, rows, unique, update, true)
}

func (q *Query[T]) insertMany(ctx context.Context, rows []T, unique, update []string, upsert bool) (int64, error) {
	if q.err != nil {
		return 0, q.err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	if err := q.auditCross(ctx, "create"); err != nil {
		return 0, err
	}
	d := q.db.Dialect
	cols := q.writable()
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = d.Quote(c.name)
	}
	if upsert && q.m.updated != nil && len(update) > 0 {
		update = append(update, "updated_at")
	}
	per := min(max(d.MaxParams()/len(cols), 1), 1000) // SQL Server takes at most 1000 rows per VALUES
	now := time.Now().UTC()
	var total int64
	err := q.db.Transaction(ctx, func(tx *DB) error {
		for start := 0; start < len(rows); start += per {
			end := min(start+per, len(rows))
			batch := rows[start:end]
			args := make([]any, 0, len(batch)*len(cols))
			groups := make([]string, len(batch))
			for i := range batch {
				v := reflect.ValueOf(&batch[i]).Elem()
				if err := q.stampTenant(ctx, v); err != nil {
					return err
				}
				stamp(q.m, v, now, true)
				for _, c := range cols {
					args = append(args, v.FieldByIndex(c.index).Interface())
				}
				groups[i] = "(" + marks(len(cols)) + ")"
			}
			s := "INSERT INTO " + d.Quote(q.m.table) + " (" + strings.Join(names, ", ") + ") VALUES " + strings.Join(groups, ", ")
			if upsert && d.Name() == "sqlserver" {
				s = mergeSQL(d, q.m.table, cols, groups, unique, update, q.m.deleted != nil)
			} else if upsert && (d.Name() == "mysql" || d.Name() == "mariadb") && q.m.tenant != nil && !q.noTenant {
				s += tenantDuplicate(d, update)
			} else if upsert {
				s += d.Upsert(unique, update, q.m.deleted != nil)
			}
			res, err := tx.Exec(ctx, rebind(d, s), args...)
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			total += n
		}
		return nil
	})
	if err == nil && total > 0 {
		action := "created"
		if upsert {
			action = "saved"
		}
		q.db.changed(ctx, Change{Table: q.m.table, Action: action, Count: total})
	}
	return total, err
}

// Save writes every column of an existing row, matched by ID.
func (q *Query[T]) Save(ctx context.Context, row *T) error {
	if q.err != nil {
		return q.err
	}
	if q.m.pk == nil {
		return errs.New("ARV-DB-012", q.m.typ.Name())
	}
	if err := q.auditCross(ctx, "save"); err != nil {
		return err
	}
	v := reflect.ValueOf(row).Elem()
	var tenantVal any
	if q.m.tenant != nil && !q.noTenant {
		val, err := q.m.tenantValue(ctx)
		if err != nil {
			return err
		}
		if v.FieldByIndex(q.m.tenant).Interface() != val {
			return errs.New("ARV-DB-018", q.m.typ.Name())
		}
		tenantVal = val
	}
	stamp(q.m, v, time.Now().UTC(), false)
	cols := q.writable()
	sets := make([]string, len(cols))
	args := make([]any, 0, len(cols)+1)
	for i, c := range cols {
		sets[i] = q.db.Dialect.Quote(c.name) + " = ?"
		args = append(args, v.FieldByIndex(c.index).Interface())
	}
	args = append(args, v.FieldByIndex(q.m.pk).Interface())
	s := "UPDATE " + q.db.Dialect.Quote(q.m.table) + " SET " + strings.Join(sets, ", ") + " WHERE " + q.db.Dialect.Quote("id") + " = ?"
	if tenantVal != nil {
		s += " AND " + q.db.Dialect.Quote("tenant_id") + " = ?"
		args = append(args, tenantVal)
	}
	if _, err := q.db.Exec(ctx, rebind(q.db.Dialect, s), args...); err != nil {
		return err
	}
	q.db.changed(ctx, Change{Table: q.m.table, Action: "updated", IDs: []int64{v.FieldByIndex(q.m.pk).Int()}, Count: 1})
	return nil
}

// movesTenant reports whether values would put a row in another tenant.
// Databases ignore the case of column names, so the check does too.
func (q *Query[T]) movesTenant(values map[string]any) bool {
	if q.m.tenant == nil || q.noTenant {
		return false
	}
	for col := range values {
		if strings.EqualFold(col, "tenant_id") {
			return true
		}
	}
	return false
}

// Update changes columns on every matching row, in one query.
// It returns how many rows changed.
func (q *Query[T]) Update(ctx context.Context, values map[string]any) (int64, error) {
	q, err := q.scoped(ctx, "update")
	if err != nil {
		return 0, err
	}
	if q.movesTenant(values) {
		return 0, errs.New("ARV-DB-018", q.m.typ.Name())
	}
	if len(values) == 0 {
		return 0, nil
	}
	if q.m.updated != nil {
		if _, ok := values["updated_at"]; !ok {
			// a copy, so the caller's map is left as it was
			withTime := make(map[string]any, len(values)+1)
			for k, v := range values {
				withTime[k] = v
			}
			withTime["updated_at"] = time.Now().UTC()
			values = withTime
		}
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sortStrings(keys)
	sets := make([]string, len(keys))
	args := make([]any, 0, len(keys)+len(q.args))
	for i, k := range keys {
		sets[i] = q.col(k) + " = ?"
		args = append(args, values[k])
	}
	n, err := q.execWhere(ctx, "UPDATE "+q.db.Dialect.Quote(q.m.table)+" SET "+strings.Join(sets, ", "), args)
	if err == nil && n > 0 && !q.quiet {
		q.db.changed(ctx, Change{Table: q.m.table, Action: "updated", Count: n})
	}
	return n, err
}

// maxUpdateRows caps one UpdateMany statement: the database reads each CASE
// from the top for every row, so very long ones cost more than they save.
const maxUpdateRows = 500

// UpdateMany gives each row its own values, keyed by ID, with one statement
// per batch instead of one per row, so saving a thousand prices costs a few
// round trips to the database, not a thousand. Rows may set different columns.
// Conditions on q still apply, rows that do not match are left alone, and all
// batches run in one transaction.
//
//	n, err := database.For[Product](db).UpdateMany(ctx, map[int64]map[string]any{
//	    1: {"price": 1500},
//	    2: {"price": 2750, "name": "Teh"},
//	})
func (q *Query[T]) UpdateMany(ctx context.Context, rows map[int64]map[string]any) (int64, error) {
	q, err := q.scoped(ctx, "update")
	if err != nil {
		return 0, err
	}
	ids := make([]int64, 0, len(rows))
	used := map[string]bool{}
	for id, values := range rows {
		if len(values) == 0 {
			continue
		}
		if q.movesTenant(values) {
			return 0, errs.New("ARV-DB-018", q.m.typ.Name())
		}
		ids = append(ids, id)
		for col := range values {
			used[col] = true
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	// The same order every time, so two writers lock rows the same way.
	slices.Sort(ids)
	cols := make([]string, 0, len(used))
	for col := range used {
		cols = append(cols, col)
	}
	sortStrings(cols)
	q = q.clone()
	quoted := make([]string, len(cols))
	for i, col := range cols {
		quoted[i] = q.col(col)
	}
	id := q.col("id")
	touch := q.m.updated != nil && !used["updated_at"]
	now := time.Now().UTC()

	// Per row: two values for each column and one for IN (...).
	spare := len(q.args) + 2 // the tenant and updated_at
	per := min(max((q.db.Dialect.MaxParams()-spare)/(2*len(cols)+1), 1), maxUpdateRows)
	var total int64
	err = q.db.Transaction(ctx, func(tx *DB) error {
		for start := 0; start < len(ids); start += per {
			batch := ids[start:min(start+per, len(ids))]
			var sets []string
			var args []any
			for i, col := range cols {
				var when strings.Builder
				for _, rowID := range batch {
					if v, ok := rows[rowID][col]; ok {
						when.WriteString(" WHEN ? THEN ?")
						args = append(args, rowID, v)
					}
				}
				if when.Len() > 0 {
					sets = append(sets, quoted[i]+" = CASE "+id+when.String()+" ELSE "+quoted[i]+" END")
				}
			}
			if touch {
				sets = append(sets, q.db.Dialect.Quote("updated_at")+" = ?")
				args = append(args, now)
			}
			values := make([]any, len(batch))
			for i, rowID := range batch {
				values[i] = rowID
			}
			part := q.Grouped().WhereIn("id", values...)
			part.db = tx
			n, err := part.execWhere(ctx, "UPDATE "+tx.Dialect.Quote(q.m.table)+" SET "+strings.Join(sets, ", "), args)
			if err != nil {
				return err
			}
			total += n
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if total > 0 && !q.quiet {
		q.db.changed(ctx, Change{Table: q.m.table, Action: "updated", Count: total})
	}
	return total, nil
}

// Delete removes every matching row. For models with SoftDeletes it fills
// deleted_at instead, and relations marked cascade_soft follow.
func (q *Query[T]) Delete(ctx context.Context) (int64, error) {
	q, err := q.scoped(ctx, "delete")
	if err != nil {
		return 0, err // never touch related rows for a query that is already wrong
	}
	if q.m.deleted == nil {
		return q.ForceDelete(ctx)
	}
	var n int64
	err = q.db.Transaction(ctx, func(tx *DB) error {
		c := q.clone()
		c.db = tx
		c.quiet = true
		if err := c.cascade(ctx, time.Now().UTC()); err != nil {
			return err
		}
		var err error
		n, err = c.Update(ctx, map[string]any{"deleted_at": time.Now().UTC()})
		if err == nil && n > 0 {
			tx.changed(ctx, Change{Table: q.m.table, Action: "deleted", Count: n})
		}
		return err
	})
	return n, err
}

// Restore brings back soft deleted rows that match.
func (q *Query[T]) Restore(ctx context.Context) (int64, error) {
	if q.m.deleted == nil {
		return 0, errs.New("ARV-DB-013", q.m.typ.Name())
	}
	q, err := q.scoped(ctx, "restore")
	if err != nil {
		return 0, err
	}
	c := q.clone()
	c.trashed = 2
	c.quiet = true
	var n int64
	err = q.db.Transaction(ctx, func(tx *DB) error {
		c.db = tx
		if err := c.cascade(ctx, time.Time{}); err != nil {
			return err
		}
		var err error
		n, err = c.Update(ctx, map[string]any{"deleted_at": nil})
		if err == nil && n > 0 {
			tx.changed(ctx, Change{Table: q.m.table, Action: "restored", Count: n})
		}
		return err
	})
	return n, err
}

// ForceDelete removes matching rows for good, soft deleted ones included.
func (q *Query[T]) ForceDelete(ctx context.Context) (int64, error) {
	q, err := q.scoped(ctx, "delete")
	if err != nil {
		return 0, err
	}
	c := q.clone()
	if c.trashed == 0 {
		c.trashed = 1
	}
	n, err := c.execWhere(ctx, "DELETE FROM "+q.db.Dialect.Quote(q.m.table), nil)
	if err == nil && n > 0 {
		q.db.changed(ctx, Change{Table: q.m.table, Action: "deleted", Count: n})
	}
	return n, err
}

// Destroy deletes rows by id (soft for SoftDeletes models).
func (q *Query[T]) Destroy(ctx context.Context, ids ...any) (int64, error) {
	return q.WhereIn("id", ids...).Delete(ctx)
}

// cascade soft deletes (or restores, when at is zero) children of the matching
// rows for relations marked cascade_soft.
func (q *Query[T]) cascade(ctx context.Context, at time.Time) error {
	for _, r := range q.m.rels {
		if !r.cascade || (r.kind != "has_many" && r.kind != "has_one") {
			continue
		}
		tm := metaOf(r.target)
		if tm.deleted == nil {
			continue
		}
		where, args := q.whereSQL()
		d := q.db.Dialect
		sub := "SELECT " + d.Quote("id") + " FROM " + d.Quote(q.m.table) + where
		var val any
		cond := d.Quote("deleted_at") + " IS NULL"
		if at.IsZero() {
			cond = d.Quote("deleted_at") + " IS NOT NULL"
		} else {
			val = at
		}
		s := "UPDATE " + d.Quote(tm.table) + " SET " + d.Quote("deleted_at") + " = ? WHERE " + cond + " AND " + d.Quote(r.fk) + " IN (" + sub + ")"
		all := append([]any{val}, args...)
		if tm.tenant != nil && q.noTenant && q.m.tenant == nil {
			if err := q.db.crossTenant(ctx, tm.table, "delete", q.crossReason); err != nil {
				return err
			}
		}
		if tm.tenant != nil && !q.noTenant {
			// The children's own tenant must match too: a child row of
			// another tenant that points at this parent stays untouched.
			tv, err := tm.tenantValue(ctx)
			if err != nil {
				return err
			}
			s += " AND " + d.Quote("tenant_id") + " = ?"
			all = append(all, tv)
		}
		if _, err := q.db.Exec(ctx, rebind(d, s), all...); err != nil {
			return err
		}
	}
	return nil
}

func (q *Query[T]) execWhere(ctx context.Context, head string, args []any) (int64, error) {
	if q.err != nil {
		return 0, q.err
	}
	where, wargs := q.whereSQL()
	res, err := q.db.Exec(ctx, rebind(q.db.Dialect, head+where), append(args, wargs...)...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ---- scanning and helpers ----

func scanAll(ctx context.Context, db *DB, m *meta, s string, args []any) ([]reflect.Value, error) {
	rows, err := db.Query(ctx, s, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []reflect.Value
	for rows.Next() {
		v := reflect.New(m.typ).Elem()
		dest := make([]any, len(names))
		for i, n := range names {
			if c, ok := m.byName[strings.ToLower(n)]; ok {
				dest[i] = scanTarget(v.FieldByIndex(c.index))
			} else {
				dest[i] = new(any)
			}
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, errs.New("ARV-DB-014", m.typ.Name()).Wrap(err)
		}
		finishScan(v, m, names, dest)
		out = append(out, v)
	}
	return out, rows.Err()
}

// SQLite returns times as text in some drivers; nullTime handles both.
type nullTime struct {
	t   *time.Time
	set bool
}

func (n *nullTime) Scan(src any) error {
	switch x := src.(type) {
	case nil:
		return nil
	case time.Time:
		*n.t, n.set = x.UTC(), true
	case string:
		return n.parse(x)
	case []byte:
		return n.parse(string(x))
	default:
		return fmt.Errorf("cannot read %T as time", src)
	}
	return nil
}

func (n *nullTime) parse(s string) error {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			*n.t, n.set = t.UTC(), true
			return nil
		}
	}
	return fmt.Errorf("cannot read %q as time", s)
}

func scanTarget(f reflect.Value) any {
	switch f.Type() {
	case timeType:
		return &nullTime{t: f.Addr().Interface().(*time.Time)}
	case reflect.PointerTo(timeType):
		var t time.Time
		return &nullTime{t: &t}
	}
	if f.Kind() == reflect.Pointer {
		return f.Addr().Interface()
	}
	if sc, ok := f.Addr().Interface().(sql.Scanner); ok {
		return sc
	}
	return &nullable{f: f}
}

// nullable lets NULL land in a plain field as its zero value.
type nullable struct{ f reflect.Value }

func (n *nullable) Scan(src any) error {
	if src == nil {
		n.f.SetZero()
		return nil
	}
	p := reflect.New(n.f.Type())
	if err := convertAssign(p.Interface(), src); err != nil {
		return err
	}
	n.f.Set(p.Elem())
	return nil
}

func convertAssign(dst, src any) error {
	// database/sql's own conversion, reached through a one-value Rows is not
	// public, so cover the common cases here.
	dv := reflect.ValueOf(dst).Elem()
	sv := reflect.ValueOf(src)
	switch s := src.(type) {
	case []byte:
		if dv.Kind() == reflect.String {
			dv.SetString(string(s))
			return nil
		}
		if dv.Kind() == reflect.Slice && dv.Type().Elem().Kind() == reflect.Uint8 {
			dv.SetBytes(append([]byte{}, s...))
			return nil
		}
		return convertAssign(dst, string(s))
	case string:
		switch dv.Kind() {
		case reflect.String:
			dv.SetString(s)
			return nil
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			var n int64
			if _, err := fmt.Sscan(s, &n); err != nil {
				return err
			}
			dv.SetInt(n)
			return nil
		case reflect.Float32, reflect.Float64:
			var f float64
			if _, err := fmt.Sscan(s, &f); err != nil {
				return err
			}
			dv.SetFloat(f)
			return nil
		case reflect.Bool:
			dv.SetBool(s == "1" || strings.EqualFold(s, "true"))
			return nil
		}
	}
	if dv.Kind() == reflect.Bool && sv.CanInt() {
		dv.SetBool(sv.Int() != 0)
		return nil
	}
	if sv.Type().ConvertibleTo(dv.Type()) {
		dv.Set(sv.Convert(dv.Type()))
		return nil
	}
	if sc, ok := dst.(sql.Scanner); ok {
		return sc.Scan(src)
	}
	return fmt.Errorf("cannot read %T into %s", src, dv.Type())
}

func finishScan(v reflect.Value, m *meta, names []string, dest []any) {
	for i, n := range names {
		c, ok := m.byName[strings.ToLower(n)]
		if !ok || c.index == nil {
			continue
		}
		f := v.FieldByIndex(c.index)
		if f.Type() == reflect.PointerTo(timeType) {
			nt := dest[i].(*nullTime)
			if nt.set {
				f.Set(reflect.ValueOf(nt.t))
			} else {
				f.SetZero()
			}
		}
	}
}

func idOf(m *meta, v reflect.Value) int64 {
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	if m.pk == nil {
		return 0
	}
	return v.FieldByIndex(m.pk).Int()
}

func marks(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// rebind turns ? marks into the dialect's placeholders ($1, @p1, ...),
// skipping text inside quotes.
func rebind(d Dialect, s string) string {
	if d.Placeholder(1) == "?" {
		return s
	}
	var b strings.Builder
	n, quote := 0, rune(0)
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"' || r == '`' || r == '[':
			quote = r
			if r == '[' {
				quote = ']'
			}
		case r == '?':
			n++
			b.WriteString(d.Placeholder(n))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// tenantDuplicate is MySQL's upsert tail for tenant models. ON DUPLICATE KEY
// UPDATE fires on any unique index, not only the columns given to Upsert, so
// each column changes only when the existing row is the same tenant's.
func tenantDuplicate(d Dialect, update []string) string {
	tid := d.Quote("tenant_id")
	sets := make([]string, len(update))
	for i, c := range update {
		col := d.Quote(c)
		sets[i] = col + " = IF(" + tid + " = VALUES(" + tid + "), VALUES(" + col + "), " + col + ")"
	}
	if len(sets) == 0 {
		return " ON DUPLICATE KEY UPDATE " + tid + " = " + tid // keep the row
	}
	return " ON DUPLICATE KEY UPDATE " + strings.Join(sets, ", ")
}

// mergeSQL builds SQL Server's upsert: MERGE matches rows on the unique
// columns, updates the listed columns and inserts the rest. HOLDLOCK stops two
// requests from inserting the same key at once.
func mergeSQL(d Dialect, table string, cols []column, groups, unique, update []string, soft bool) string {
	names := make([]string, len(cols))
	src := make([]string, len(cols))
	for i, c := range cols {
		names[i] = d.Quote(c.name)
		src[i] = "s." + d.Quote(c.name)
	}
	on := make([]string, len(unique))
	for i, u := range unique {
		on[i] = "t." + d.Quote(u) + " = s." + d.Quote(u)
	}
	if soft {
		on = append(on, "t."+d.Quote("deleted_at")+" IS NULL")
	}
	s := "MERGE INTO " + d.Quote(table) + " WITH (HOLDLOCK) AS t USING (VALUES " + strings.Join(groups, ", ") +
		") AS s (" + strings.Join(names, ", ") + ") ON " + strings.Join(on, " AND ")
	if len(update) > 0 {
		sets := make([]string, len(update))
		for i, u := range update {
			sets[i] = "t." + d.Quote(u) + " = s." + d.Quote(u)
		}
		s += " WHEN MATCHED THEN UPDATE SET " + strings.Join(sets, ", ")
	}
	return s + " WHEN NOT MATCHED THEN INSERT (" + strings.Join(names, ", ") + ") VALUES (" + strings.Join(src, ", ") + ");"
}
