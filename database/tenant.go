package database

import (
	"context"
	"reflect"
	"strconv"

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
func (q *Query[T]) WithoutTenant() *Query[T] {
	c := q.clone()
	c.noTenant = true
	c.tenantCond, c.tenantVal = "", nil
	return c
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
// call more than once.
func (q *Query[T]) scoped(ctx context.Context) (*Query[T], error) {
	if q.err != nil {
		return q, q.err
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
