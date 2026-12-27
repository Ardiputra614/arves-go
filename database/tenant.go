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
// The reason is required: without one, a query on a tenant model fails with
// ARV-DB-023. It goes to the audit trail (see OnCrossTenant) each time such a
// query runs, and GuardCrossTenant can refuse it:
//
//	database.For[Invoice](db).WithoutTenant("monthly report").Get(ctx)
func (q *Query[T]) WithoutTenant(reason ...string) *Query[T] {
	c := q.clone()
	c.noTenant = true
	c.tenantCond, c.tenantVal = "", nil
	c.crossReason = strings.TrimSpace(strings.Join(reason, " "))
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
	mu     sync.RWMutex
	fns    []func(context.Context, CrossTenant)
	guards []func(context.Context, CrossTenant) error
}

// OnCrossTenant runs fn each time a query on a BelongsToTenant model runs
// WithoutTenant, so cross-tenant access leaves an audit trail. Keep fn quick;
// it runs before the query. With no fn, such queries are logged at Info level.
//
//	app.DB.OnCrossTenant(func(ctx context.Context, c database.CrossTenant) {
//	    audit.Write(ctx, "cross-tenant", c) // your own audit table
//	})
func (db *DB) OnCrossTenant(fn func(ctx context.Context, c CrossTenant)) {
	h := db.crossHooks()
	h.mu.Lock()
	h.fns = append(h.fns, fn)
	h.mu.Unlock()
}

// GuardCrossTenant enforces who may cross tenants: fn runs before every query
// on a tenant model that ran WithoutTenant, and an error from it refuses the
// query with ARV-DB-024. Refused queries are logged as warnings.
//
//	app.DB.GuardCrossTenant(func(ctx context.Context, c database.CrossTenant) error {
//	    if c.Tenant != "" { // a tenant's own request must stay in its tenant
//	        return errors.New("cross-tenant query inside a tenant request")
//	    }
//	    return nil
//	})
func (db *DB) GuardCrossTenant(fn func(ctx context.Context, c CrossTenant) error) {
	h := db.crossHooks()
	h.mu.Lock()
	h.guards = append(h.guards, fn)
	h.mu.Unlock()
}

// crossHooks is made by Open and Wrap, so transactions and copies share it.
func (db *DB) crossHooks() *crossHooks {
	if db.cross == nil {
		db.cross = &crossHooks{}
	}
	return db.cross
}

// auditCross checks and reports a WithoutTenant query on a tenant model, once
// per call of a public method.
func (q *Query[T]) auditCross(ctx context.Context, action string) error {
	if q.m.tenant == nil || !q.noTenant || q.audited {
		return nil
	}
	return q.db.crossTenant(ctx, q.m.table, action, q.crossReason)
}

// crossTenant lets one access across tenants through: it needs a reason, asks
// the guards and writes the audit trail.
func (db *DB) crossTenant(ctx context.Context, table, action, reason string) error {
	if reason == "" {
		return errs.New("ARV-DB-023", table)
	}
	c := CrossTenant{Table: table, Action: action, Reason: reason}
	c.Tenant, _ = tenant.ID(ctx)
	var fns []func(context.Context, CrossTenant)
	var guards []func(context.Context, CrossTenant) error
	if db.cross != nil {
		db.cross.mu.RLock()
		fns = append(fns, db.cross.fns...)
		guards = append(guards, db.cross.guards...)
		db.cross.mu.RUnlock()
	}
	lg := db.Logger
	if lg == nil {
		lg = slog.Default()
	}
	for _, guard := range guards {
		if err := guard(ctx, c); err != nil {
			lg.WarnContext(ctx, "database: cross-tenant query refused", "table", c.Table, "action", c.Action, "reason", c.Reason, "tenant", c.Tenant, "err", err)
			return errs.New("ARV-DB-024", table).Wrap(err)
		}
	}
	if len(fns) == 0 {
		lg.InfoContext(ctx, "database: cross-tenant query", "table", c.Table, "action", c.Action, "reason", c.Reason, "tenant", c.Tenant)
		return nil
	}
	for _, fn := range fns {
		fn(ctx, c)
	}
	return nil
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
		if err := q.auditCross(ctx, action); err != nil {
			return q, err
		}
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
