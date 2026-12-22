package database

import (
	"context"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/tenant"
)

// BelongsToTenant marks a model whose rows each belong to one tenant, with a
// numeric tenant_id column. Embed it:
//
//	type Invoice struct {
//	    database.Model
//	    database.BelongsToTenant
//	    Total int64 `db:"total"`
//	}
//
// Queries on such a model then need a tenant in the context (see package
// tenant). They read, update and delete only that tenant's rows, new rows
// get its id, and a query with no tenant fails with ARV-DB-017 instead of
// touching every tenant. Use WithoutTenant for jobs that really span tenants.
type BelongsToTenant struct {
	TenantID int64 `db:"tenant_id" json:"tenant_id"`
}

// BelongsToTenantKey is BelongsToTenant for text tenant ids, such as UUIDs or slugs.
type BelongsToTenantKey struct {
	TenantID string `db:"tenant_id" json:"tenant_id"`
}

var (
	tenantIntType = reflect.TypeOf(BelongsToTenant{})
	tenantKeyType = reflect.TypeOf(BelongsToTenantKey{})
)

// WithoutTenant turns tenant scoping off for this query, for admin tools,
// reports and jobs that must see every tenant. Every use is a place to
// review: it is the only way around tenant isolation in the query builder.
//
// Give a short reason; it goes to the audit trail (see OnCrossTenant) each
// time such a query runs on a tenant model:
//
//	database.For[Invoice](db).WithoutTenant("monthly report").Get(ctx)
func (q *Query[T]) WithoutTenant(reason ...string) *Query[T] {
	c := q.clone()
	c.noTenant = true
	c.tenantCond, c.tenantVal = "", nil
	c.crossReason = strings.Join(reason, " ")
	return c
}

// CrossTenant is one query on a tenant model that ran WithoutTenant.
type CrossTenant struct {
	Table  string `json:"table"`
	Action string `json:"action"` // read, count, create, update, delete, restore, save
	Reason string `json:"reason"` // what WithoutTenant was given
	Tenant string `json:"tenant"` // the request's tenant, if it had one
}

type crossHooks struct {
	mu  sync.RWMutex
	fns []func(context.Context, CrossTenant)
}

// OnCrossTenant runs fn each time a query on a BelongsToTenant model runs
// WithoutTenant, so cross-tenant access leaves an audit trail. Keep fn quick;
// it runs before the query. With no fn, such queries are logged at Info level.
//
//	app.DB.OnCrossTenant(func(ctx context.Context, c database.CrossTenant) {
//	    audit.Write(ctx, "cross-tenant", c) // your own audit table
//	})
func (db *DB) OnCrossTenant(fn func(ctx context.Context, c CrossTenant)) {
	if db.cross == nil {
		db.cross = &crossHooks{}
	}
	db.cross.mu.Lock()
	db.cross.fns = append(db.cross.fns, fn)
	db.cross.mu.Unlock()
}

// auditCross reports a WithoutTenant query on a tenant model, once per call
// of a public method.
func (q *Query[T]) auditCross(ctx context.Context, action string) {
	if q.m.tenant == nil || !q.noTenant || q.audited {
		return
	}
	c := CrossTenant{Table: q.m.table, Action: action, Reason: q.crossReason}
	c.Tenant, _ = tenant.ID(ctx)
	var fns []func(context.Context, CrossTenant)
	if q.db.cross != nil {
		q.db.cross.mu.RLock()
		fns = append(fns, q.db.cross.fns...)
		q.db.cross.mu.RUnlock()
	}
	if len(fns) == 0 {
		lg := q.db.Logger
		if lg == nil {
			lg = slog.Default()
		}
		lg.InfoContext(ctx, "database: cross-tenant query", "table", c.Table, "action", c.Action, "reason", c.Reason, "tenant", c.Tenant)
		return
	}
	for _, fn := range fns {
		fn(ctx, c)
	}
}

// tenantValue turns the context's tenant id into the model's column type.
func (m *meta) tenantValue(ctx context.Context) (any, error) {
	id, ok := tenant.ID(ctx)
	if !ok {
		return nil, errs.New("ARV-DB-017", m.typ.Name())
	}
	if m.tenantField().Kind() == reflect.String {
		return id, nil
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		return nil, errs.New("ARV-DB-017", m.typ.Name())
	}
	return n, nil
}

func (m *meta) tenantField() reflect.Type {
	return m.typ.FieldByIndex(m.tenant).Type
}

// scoped adds the tenant condition when the model needs one. It is safe to
// call more than once. action names the operation for the audit trail of
// WithoutTenant queries.
func (q *Query[T]) scoped(ctx context.Context, action string) (*Query[T], error) {
	if q.err != nil {
		return q, q.err
	}
	if q.noTenant && q.m.tenant != nil && !q.audited {
		q.auditCross(ctx, action)
		q = q.clone()
		q.audited = true // inner steps (cascade, Update in Delete) are part of this call
		return q, nil
	}
	if q.m.tenant == nil || q.noTenant || q.tenantCond != "" {
		return q, nil
	}
	val, err := q.m.tenantValue(ctx)
	if err != nil {
		return q, err
	}
	c := q.clone()
	c.tenantCond = q.db.Dialect.Quote("tenant_id") + " = ?"
	c.tenantVal = val
	return c, nil
}

// stampTenant gives a new row the context's tenant, and refuses a row that
// names another tenant.
func (q *Query[T]) stampTenant(ctx context.Context, v reflect.Value) error {
	if q.m.tenant == nil || q.noTenant {
		return nil
	}
	val, err := q.m.tenantValue(ctx)
	if err != nil {
		return err
	}
	f := v.FieldByIndex(q.m.tenant)
	if !f.IsZero() && f.Interface() != val {
		return errs.New("ARV-DB-018", q.m.typ.Name())
	}
	f.Set(reflect.ValueOf(val))
	return nil
}
