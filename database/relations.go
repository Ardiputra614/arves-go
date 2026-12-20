package database

import (
	"context"
	"reflect"
	"strings"
)

// loadRelation fills relation r on every element of owners (a slice of the
// owner model) with one query, or two for many_to_many.
func loadRelation(ctx context.Context, db *DB, om *meta, r *relation, owners reflect.Value, noTenant bool) error {
	tm := metaOf(r.target)
	d := db.Dialect
	switch r.kind {
	case "belongs_to":
		fkCol, ok := om.byName[r.fk]
		if !ok {
			return errOf("ARV-DB-015", r.fk, om.table)
		}
		keys := uniqueKeys(owners, func(v reflect.Value) any { return v.FieldByIndex(fkCol.index).Interface() })
		related, err := fetchIn(ctx, db, tm, "id", keys, noTenant)
		if err != nil {
			return err
		}
		byID := map[any]reflect.Value{}
		for _, rv := range related {
			byID[norm(rv.FieldByIndex(tm.pk).Interface())] = rv
		}
		for i := 0; i < owners.Len(); i++ {
			o := owners.Index(i)
			if rv, ok := byID[norm(o.FieldByIndex(fkCol.index).Interface())]; ok {
				setOne(o.FieldByIndex(r.index), rv, r.ptr)
			}
		}
	case "has_one", "has_many":
		fkCol, ok := tm.byName[r.fk]
		if !ok {
			return errOf("ARV-DB-015", r.fk, tm.table)
		}
		keys := uniqueKeys(owners, func(v reflect.Value) any { return v.FieldByIndex(om.pk).Interface() })
		related, err := fetchIn(ctx, db, tm, r.fk, keys, noTenant)
		if err != nil {
			return err
		}
		groups := map[any][]reflect.Value{}
		for _, rv := range related {
			k := norm(rv.FieldByIndex(fkCol.index).Interface())
			groups[k] = append(groups[k], rv)
		}
		for i := 0; i < owners.Len(); i++ {
			o := owners.Index(i)
			g := groups[norm(o.FieldByIndex(om.pk).Interface())]
			if r.many {
				setMany(o.FieldByIndex(r.index), g, r.elemPtr)
			} else if len(g) > 0 {
				setOne(o.FieldByIndex(r.index), g[0], r.ptr)
			}
		}
	case "many_to_many":
		if !validIdent(r.pivot) || !validIdent(r.pivotFK) || !validIdent(r.pivotRK) {
			return errOf("ARV-DB-006", r.pivot)
		}
		keys := uniqueKeys(owners, func(v reflect.Value) any { return v.FieldByIndex(om.pk).Interface() })
		if len(keys) == 0 {
			return nil
		}
		s := "SELECT " + d.Quote(r.pivotFK) + ", " + d.Quote(r.pivotRK) + " FROM " + d.Quote(r.pivot) +
			" WHERE " + d.Quote(r.pivotFK) + " IN (" + marks(len(keys)) + ")"
		rows, err := db.Query(ctx, rebind(d, s), keys...)
		if err != nil {
			return err
		}
		links := map[any][]any{}
		var relKeys []any
		seen := map[any]bool{}
		for rows.Next() {
			var a, b int64
			if err := rows.Scan(&a, &b); err != nil {
				rows.Close()
				return err
			}
			links[a] = append(links[a], b)
			if !seen[b] {
				seen[b] = true
				relKeys = append(relKeys, b)
			}
		}
		rows.Close()
		related, err := fetchIn(ctx, db, tm, "id", relKeys, noTenant)
		if err != nil {
			return err
		}
		byID := map[any]reflect.Value{}
		for _, rv := range related {
			byID[norm(rv.FieldByIndex(tm.pk).Interface())] = rv
		}
		for i := 0; i < owners.Len(); i++ {
			o := owners.Index(i)
			var g []reflect.Value
			for _, id := range links[norm(o.FieldByIndex(om.pk).Interface())] {
				if rv, ok := byID[id]; ok {
					g = append(g, rv)
				}
			}
			setMany(o.FieldByIndex(r.index), g, r.elemPtr)
		}
	default:
		return errOf("ARV-DB-016", r.kind, r.name)
	}
	return nil
}

// fetchIn reads rows of tm whose col is in keys, in batches that fit the
// database's parameter limit, hiding soft deleted rows.
func fetchIn(ctx context.Context, db *DB, tm *meta, col string, keys []any, noTenant bool) ([]reflect.Value, error) {
	var tenantVal any
	if tm.tenant != nil && !noTenant {
		val, err := tm.tenantValue(ctx)
		if err != nil {
			return nil, err
		}
		tenantVal = val
	}
	var out []reflect.Value
	d := db.Dialect
	per := d.MaxParams() - 1
	for start := 0; start < len(keys); start += per {
		batch := keys[start:min(start+per, len(keys))]
		s := "SELECT * FROM " + d.Quote(tm.table) + " WHERE " + d.Quote(col) + " IN (" + marks(len(batch)) + ")"
		if tm.deleted != nil {
			s += " AND " + d.Quote("deleted_at") + " IS NULL"
		}
		args := batch
		if tenantVal != nil {
			s += " AND " + d.Quote("tenant_id") + " = ?"
			args = append(append([]any{}, batch...), tenantVal)
		}
		vals, err := scanAll(ctx, db, tm, rebind(d, s), args)
		if err != nil {
			return nil, err
		}
		out = append(out, vals...)
	}
	return out, nil
}

func uniqueKeys(owners reflect.Value, key func(reflect.Value) any) []any {
	seen := map[any]bool{}
	var out []any
	for i := 0; i < owners.Len(); i++ {
		k := norm(key(owners.Index(i)))
		if k == nil || k == int64(0) || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

// norm makes ids comparable as map keys whatever integer type they use.
func norm(v any) any {
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	switch {
	case rv.CanInt():
		return rv.Int()
	case rv.CanUint():
		return int64(rv.Uint())
	case rv.Kind() == reflect.String:
		return strings.Clone(rv.String())
	}
	return rv.Interface()
}

func setOne(f, v reflect.Value, ptr bool) {
	if ptr {
		p := reflect.New(v.Type())
		p.Elem().Set(v)
		f.Set(p)
		return
	}
	f.Set(v)
}

func setMany(f reflect.Value, vals []reflect.Value, elemPtr bool) {
	s := reflect.MakeSlice(f.Type(), 0, len(vals))
	for _, v := range vals {
		if elemPtr {
			p := reflect.New(v.Type())
			p.Elem().Set(v)
			v = p
		}
		s = reflect.Append(s, v)
	}
	f.Set(s)
}
