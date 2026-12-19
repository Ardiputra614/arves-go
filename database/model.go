package database

import (
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Model gives a struct the usual id and timestamp columns. Embed it:
//
//	type Product struct {
//	    database.Model
//	    Name  string `db:"name"`
//	    Price int64  `db:"price"`
//	}
type Model struct {
	ID        int64     `db:"id" json:"id"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
}

// SoftDeletes makes Delete fill deleted_at instead of removing the row.
// Deleted rows are hidden from every query unless WithTrashed or OnlyTrashed
// is used. Restore brings them back and ForceDelete removes them for good.
type SoftDeletes struct {
	DeletedAt *time.Time `db:"deleted_at" json:"deleted_at,omitempty"`
}

// Trashed reports whether the row is soft deleted.
func (s SoftDeletes) Trashed() bool { return s.DeletedAt != nil }

// Tabler lets a model choose its table name. Without it, Product -> products.
type Tabler interface{ TableName() string }

type column struct {
	name  string
	index []int
}

type relation struct {
	name    string
	kind    string // belongs_to, has_one, has_many, many_to_many
	index   []int
	target  reflect.Type // struct type of the related model
	many    bool
	ptr     bool // field is *T (has_one / belongs_to)
	elemPtr bool // field is []*T
	fk      string
	pivot   string
	pivotFK string // pivot column pointing at owner
	pivotRK string // pivot column pointing at related
	cascade bool   // cascade_soft: soft delete children with the parent
}

type meta struct {
	typ     reflect.Type
	table   string
	cols    []column
	byName  map[string]column
	pk      []int
	created []int
	updated []int
	deleted []int
	tenant  []int // tenant_id field, for models that embed BelongsToTenant
	rels    map[string]*relation
}

var metas sync.Map // reflect.Type -> *meta

func metaOf(t reflect.Type) *meta {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if m, ok := metas.Load(t); ok {
		return m.(*meta)
	}
	m := &meta{typ: t, byName: map[string]column{}, rels: map[string]*relation{}}
	if tb, ok := reflect.New(t).Interface().(Tabler); ok {
		m.table = tb.TableName()
	} else {
		m.table = plural(snake(t.Name()))
	}
	walk(t, nil, m)
	metas.Store(t, m)
	return m
}

var timeType = reflect.TypeOf(time.Time{})

func walk(t reflect.Type, prefix []int, m *meta) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		idx := append(append([]int{}, prefix...), i)
		if !f.IsExported() {
			continue
		}
		if rel := f.Tag.Get("rel"); rel != "" {
			m.rels[f.Name] = parseRel(f, idx, rel, t)
			continue
		}
		tag := f.Tag.Get("db")
		if tag == "-" {
			continue
		}
		if f.Anonymous && tag == "" && f.Type.Kind() == reflect.Struct && f.Type != timeType {
			walk(f.Type, idx, m)
			if f.Type == tenantIntType || f.Type == tenantKeyType {
				m.tenant = m.byName["tenant_id"].index
			}
			continue
		}
		name := tag
		if name == "" {
			name = snake(f.Name)
		}
		c := column{name: name, index: idx}
		m.cols = append(m.cols, c)
		m.byName[name] = c
		switch name {
		case "id":
			m.pk = idx
		case "created_at":
			m.created = idx
		case "updated_at":
			m.updated = idx
		case "deleted_at":
			m.deleted = idx
		}
	}
}

func parseRel(f reflect.StructField, idx []int, tag string, owner reflect.Type) *relation {
	parts := strings.Split(tag, ",")
	r := &relation{name: f.Name, kind: strings.TrimSpace(parts[0]), index: idx}
	ft := f.Type
	if ft.Kind() == reflect.Slice {
		r.many = true
		ft = ft.Elem()
		if ft.Kind() == reflect.Pointer {
			r.elemPtr = true
			ft = ft.Elem()
		}
	} else if ft.Kind() == reflect.Pointer {
		r.ptr = true
		ft = ft.Elem()
	}
	r.target = ft
	for _, p := range parts[1:] {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch k {
		case "fk":
			r.fk = v
		case "pivot":
			r.pivot = v
		case "pivot_fk":
			r.pivotFK = v
		case "pivot_rk":
			r.pivotRK = v
		case "cascade_soft":
			r.cascade = true
		}
	}
	ownerKey := snake(owner.Name()) + "_id"
	switch r.kind {
	case "belongs_to":
		if r.fk == "" {
			r.fk = snake(f.Name) + "_id"
		}
	case "has_one", "has_many":
		if r.fk == "" {
			r.fk = ownerKey
		}
	case "many_to_many":
		if r.pivotFK == "" {
			r.pivotFK = ownerKey
		}
		if r.pivotRK == "" {
			r.pivotRK = snake(ft.Name()) + "_id"
		}
		if r.pivot == "" {
			a, b := snake(owner.Name()), snake(ft.Name())
			if a > b {
				a, b = b, a
			}
			r.pivot = a + "_" + b
		}
	}
	return r
}

var ident = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)?$`)

func validIdent(s string) bool { return ident.MatchString(s) }

func snake(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		if unicode.IsUpper(r) {
			if i > 0 && (unicode.IsLower(rs[i-1]) || (i+1 < len(rs) && unicode.IsLower(rs[i+1]))) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func plural(s string) string {
	switch {
	case strings.HasSuffix(s, "y") && len(s) > 1 && !strings.ContainsRune("aeiou", rune(s[len(s)-2])):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}
	return s + "s"
}
