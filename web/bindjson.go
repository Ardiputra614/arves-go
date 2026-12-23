package web

import (
	"encoding"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
)

// inputField is one field of a struct that a request may fill.
type inputField struct {
	name   string
	index  []int // path through embedded structs
	quoted bool  // json:"price,string"
}

// managedColumns belong to the framework, not to the request: a client that
// could set them would overwrite another row or write into another tenant.
var managedColumns = map[string]bool{"id": true, "tenant_id": true, "created_at": true, "updated_at": true, "deleted_at": true}

// databasePkg holds Model, SoftDeletes and BelongsToTenant. Only its path is
// needed, so web does not import the package.
const databasePkg = "github.com/Ardiputra614/arves-go/database"

// closed reports a field that no request may fill, whatever its tags say:
// the parts of a model the framework fills itself, and form:"-".
func closed(f reflect.StructField) bool {
	t := f.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.PkgPath() == databasePkg {
		return true
	}
	col, _, _ := strings.Cut(f.Tag.Get("db"), ",")
	form, _, _ := strings.Cut(f.Tag.Get("form"), ",")
	return managedColumns[col] || form == "-"
}

// formName is the field's name in a form: its form tag, else its json tag,
// or "" when a form may not fill it.
func formName(f reflect.StructField) string {
	if !f.IsExported() || closed(f) {
		return ""
	}
	return tagName(f, "form", "json")
}

func tagName(f reflect.StructField, tags ...string) string {
	for _, tag := range tags {
		if name, _, _ := strings.Cut(f.Tag.Get(tag), ","); name == "-" {
			return ""
		} else if name != "" {
			return name
		}
	}
	return ""
}

var jsonFieldCache sync.Map // reflect.Type -> []inputField

// jsonFields lists the fields of struct type t that JSON may fill: those a
// form may fill, by their json tag, else their form tag. Embedded structs of
// the app add their own listed fields, as in encoding/json.
func jsonFields(t reflect.Type) []inputField {
	if v, ok := jsonFieldCache.Load(t); ok {
		return v.([]inputField)
	}
	var out []inputField
	taken := map[string]bool{}
	type level struct {
		t     reflect.Type
		index []int
	}
	seen := map[reflect.Type]bool{t: true}
	for todo := []level{{t: t}}; len(todo) > 0; {
		var next []level
		for _, l := range todo { // one depth at a time: the outer field wins
			for i := range l.t.NumField() {
				f := l.t.Field(i)
				if closed(f) || f.Tag.Get("json") == "-" {
					continue
				}
				index := append(append([]int{}, l.index...), i)
				name := tagName(f, "json", "form")
				if name == "" {
					et := f.Type
					if et.Kind() == reflect.Pointer && f.IsExported() {
						et = et.Elem()
					}
					if f.Anonymous && et.Kind() == reflect.Struct && !seen[et] {
						seen[et] = true
						next = append(next, level{et, index})
					}
					continue
				}
				if f.IsExported() && !taken[name] {
					taken[name] = true
					_, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
					out = append(out, inputField{name: name, index: index, quoted: hasOption(opts, "string") && isScalar(f.Type)})
				}
			}
		}
		todo = next
	}
	jsonFieldCache.Store(t, out)
	return out
}

func hasOption(opts, want string) bool {
	for _, o := range strings.Split(opts, ",") {
		if o == want {
			return true
		}
	}
	return false
}

func isScalar(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	k := t.Kind()
	return k == reflect.String || (k >= reflect.Bool && k <= reflect.Float64)
}

func findField(fields []inputField, key string) (inputField, bool) {
	for _, f := range fields {
		if f.name == key {
			return f, true
		}
	}
	for _, f := range fields { // encoding/json ignores case as well
		if strings.EqualFold(f.name, key) {
			return f, true
		}
	}
	return inputField{}, false
}

var (
	errJSONType  = errors.New("a JSON value has the wrong type")
	errJSONDepth = errors.New("the JSON is nested too deep")
)

// maxJSONDepth is the depth encoding/json stops at. It keeps a type that
// contains itself from using up the stack.
const maxJSONDepth = 10_000

// jsonBinder reads JSON into a value like encoding/json, but fills only
// listed struct fields, at every depth. It reads the body once, as a stream.
type jsonBinder struct {
	dec   *json.Decoder
	depth int
}

var (
	jsonUnmarshaler = reflect.TypeFor[json.Unmarshaler]()
	textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()
)

// plain reports a type that holds no struct fields to filter, or that reads
// its own JSON (such as time.Time): encoding/json may fill it directly.
func plain(t reflect.Type) bool { return plainAt(t, 0) }

func plainAt(t reflect.Type, depth int) bool {
	if depth > 20 {
		return false // a type made of itself, such as type tree map[string]tree
	}
	if p := reflect.PointerTo(t); p.Implements(jsonUnmarshaler) || p.Implements(textUnmarshaler) {
		return true
	}
	switch t.Kind() {
	case reflect.Struct, reflect.Interface:
		return false
	case reflect.Map:
		return t.Elem().Kind() == reflect.Interface || plainAt(t.Elem(), depth+1)
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return plainAt(t.Elem(), depth+1)
	}
	return true
}

func (b *jsonBinder) value(v reflect.Value) error {
	if v.Kind() == reflect.Interface && (v.IsNil() || v.Elem().Kind() != reflect.Pointer || v.Elem().IsNil()) {
		return b.dec.Decode(v.Addr().Interface()) // any: maps and lists, no struct
	}
	if v.Kind() == reflect.Interface {
		return b.value(v.Elem().Elem()) // a pointer inside: fill what it points to
	}
	if plain(v.Type()) {
		return b.dec.Decode(v.Addr().Interface())
	}
	tok, err := b.dec.Token()
	if err != nil {
		return err
	}
	if b.depth++; b.depth > maxJSONDepth {
		return errJSONDepth
	}
	defer func() { b.depth-- }()
	return b.open(tok, v)
}

// open fills v from the value that starts with tok.
func (b *jsonBinder) open(tok json.Token, v reflect.Value) error {
	if tok == nil { // null empties what can be empty and changes nothing else
		switch v.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map:
			v.SetZero()
		}
		return nil
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		return b.open(tok, v.Elem())
	case reflect.Struct:
		return b.object(tok, func(key string) error { return b.field(v, key) })
	case reflect.Map:
		if v.IsNil() {
			v.Set(reflect.MakeMap(v.Type()))
		}
		return b.object(tok, func(key string) error { return b.entry(v, key) })
	case reflect.Slice:
		out := reflect.MakeSlice(v.Type(), 0, 0)
		err := b.list(tok, func(int) error {
			el := reflect.New(v.Type().Elem()).Elem()
			err := b.value(el)
			out = reflect.Append(out, el)
			return err
		})
		v.Set(out)
		return err
	case reflect.Array:
		n := 0
		err := b.list(tok, func(i int) error {
			if n = i + 1; i >= v.Len() {
				return b.skip()
			}
			v.Index(i).SetZero()
			return b.value(v.Index(i))
		})
		for ; n < v.Len(); n++ {
			v.Index(n).SetZero()
		}
		return err
	}
	return errJSONType
}

func (b *jsonBinder) object(tok json.Token, each func(key string) error) error {
	if tok != json.Delim('{') {
		return errJSONType
	}
	for b.dec.More() {
		key, err := b.dec.Token()
		if err != nil {
			return err
		}
		name, ok := key.(string)
		if !ok {
			return errJSONType
		}
		if err := each(name); err != nil {
			return err
		}
	}
	_, err := b.dec.Token() // }
	return err
}

func (b *jsonBinder) list(tok json.Token, each func(i int) error) error {
	if tok != json.Delim('[') {
		return errJSONType
	}
	for i := 0; b.dec.More(); i++ {
		if err := each(i); err != nil {
			return err
		}
	}
	_, err := b.dec.Token() // ]
	return err
}

func (b *jsonBinder) skip() error {
	var raw json.RawMessage
	return b.dec.Decode(&raw)
}

func (b *jsonBinder) field(v reflect.Value, key string) error {
	f, ok := findField(jsonFields(v.Type()), key)
	if !ok {
		return b.skip()
	}
	for _, i := range f.index {
		if v.Kind() == reflect.Pointer { // an embedded *struct
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(i)
	}
	if !f.quoted {
		return b.value(v)
	}
	var s *string
	if err := b.dec.Decode(&s); err != nil || s == nil {
		return err
	}
	return json.Unmarshal([]byte(*s), v.Addr().Interface())
}

func (b *jsonBinder) entry(m reflect.Value, key string) error {
	// Let encoding/json turn the text into a key of the map's type.
	name, err := json.Marshal(key)
	if err != nil {
		return err
	}
	keys := reflect.New(reflect.MapOf(m.Type().Key(), reflect.TypeFor[bool]()))
	if err := json.Unmarshal([]byte("{"+string(name)+":true}"), keys.Interface()); err != nil {
		return err
	}
	el := reflect.New(m.Type().Elem()).Elem()
	if err := b.value(el); err != nil {
		return err
	}
	m.SetMapIndex(keys.Elem().MapKeys()[0], el)
	return nil
}
