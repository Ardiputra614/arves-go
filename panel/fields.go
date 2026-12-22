package panel

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Column is one column of the list table.
type Column struct {
	Col        string
	label      string
	kind       string // text, money, badge, date, bool
	searchable bool
	sortable   bool
}

// Text shows a column as text.
func Text(col string) *Column { return &Column{Col: col, kind: "text"} }

// Money shows a whole number as rupiah.
func Money(col string) *Column { return &Column{Col: col, kind: "money"} }

// Badge shows a value as a coloured badge.
func Badge(col string) *Column { return &Column{Col: col, kind: "badge"} }

// Date shows a time as a date.
func Date(col string) *Column { return &Column{Col: col, kind: "date"} }

// Bool shows a yes/no value.
func Bool(col string) *Column { return &Column{Col: col, kind: "bool"} }

// Label sets the heading.
func (c *Column) Label(s string) *Column { c.label = s; return c }

// Searchable adds the column to the search box.
func (c *Column) Searchable() *Column { c.searchable = true; return c }

// Sortable lets users sort by the column.
func (c *Column) Sortable() *Column { c.sortable = true; return c }

// Heading returns the label or a title made from the column name.
func (c *Column) Heading() string {
	if c.label != "" {
		return c.label
	}
	return title(c.Col)
}

// Kind returns how the column is shown.
func (c *Column) Kind() string { return c.kind }

// IsSortable reports whether the column can be sorted.
func (c *Column) IsSortable() bool { return c.sortable }

// Option is one choice of a select field or filter.
type Option struct{ Value, Label string }

// Field is one input of the create and edit form.
type Field struct {
	Col      string
	label    string
	kind     string // text, number, money, textarea, select, toggle, date, email, password, file, image
	required bool
	min, max *float64
	options  []Option
	load     func() []Option
	help     string
	dir      string   // file and image: folder on the disk
	types    []string // file and image: allowed content types
	maxSize  int64    // file and image: bytes
}

func field(col, kind string) *Field { return &Field{Col: col, kind: kind} }

// TextInput is a one-line text input.
func TextInput(col string) *Field { return field(col, "text") }

// EmailInput is an email input.
func EmailInput(col string) *Field { return field(col, "email") }

// NumberInput is a number input.
func NumberInput(col string) *Field { return field(col, "number") }

// MoneyInput is a rupiah input that accepts 125.000.
func MoneyInput(col string) *Field { return field(col, "money") }

// Textarea is a multi-line text input.
func Textarea(col string) *Field { return field(col, "textarea") }

// DateInput is a date input.
func DateInput(col string) *Field { return field(col, "date") }

// Toggle is an on/off switch.
func Toggle(col string) *Field { return field(col, "toggle") }

var imageTypes = []string{"image/jpeg", "image/png", "image/webp", "image/gif"}

// ImageInput uploads a picture (JPG, PNG, WebP or GIF, up to 2 MB). The
// column keeps the stored name, such as "products/Ab3x.jpg".
func ImageInput(col string) *Field {
	f := field(col, "image")
	f.types = imageTypes
	return f
}

// FileInput uploads a file (pictures and PDF by default, up to 2 MB). The
// column keeps the stored name. Change the list with Types.
func FileInput(col string) *Field {
	f := field(col, "file")
	f.types = append([]string{"application/pdf"}, imageTypes...)
	return f
}

// Dir puts uploads in a folder of the disk: ImageInput("photo").Dir("products").
func (f *Field) Dir(dir string) *Field { f.dir = dir; return f }

// Types sets the allowed content types, read from the file itself. HTML, SVG
// and XML are always refused.
func (f *Field) Types(types ...string) *Field { f.types = types; return f }

// MaxSize sets the largest upload in bytes (default 2 MB). Raise the app's
// BodyLimit too for files near 10 MB.
func (f *Field) MaxSize(n int64) *Field { f.maxSize = n; return f }

func (f *Field) isFile() bool { return f.kind == "file" || f.kind == "image" }

// Select is a dropdown with fixed choices: Select("status", "aktif", "draf").
func Select(col string, values ...string) *Field {
	f := field(col, "select")
	for _, v := range values {
		f.options = append(f.options, Option{v, title(v)})
	}
	return f
}

// Options replaces the choices of a select, for labels that differ from values.
func (f *Field) Options(o ...Option) *Field { f.options = o; return f }

// OptionsFrom loads the choices each time the form is shown or checked, for
// choices that live in a table, such as categories added after start up.
func (f *Field) OptionsFrom(fn func() []Option) *Field { f.load = fn; return f }

// Label sets the label.
func (f *Field) Label(s string) *Field { f.label = s; return f }

// Help sets a short hint under the input.
func (f *Field) Help(s string) *Field { f.help = s; return f }

// Required makes the field required.
func (f *Field) Required() *Field { f.required = true; return f }

// Min sets the smallest number, or the shortest text.
func (f *Field) Min(n float64) *Field { f.min = &n; return f }

// Max sets the largest number, or the longest text.
func (f *Field) Max(n float64) *Field { f.max = &n; return f }

// Heading returns the label or a title made from the column name.
func (f *Field) Heading() string {
	if f.label != "" {
		return f.label
	}
	return title(f.Col)
}

// Kind returns the input type.
func (f *Field) Kind() string { return f.kind }

// IsRequired reports whether the field is required.
func (f *Field) IsRequired() bool { return f.required }

// Choices returns the select options.
func (f *Field) Choices() []Option {
	if f.load != nil {
		return f.load()
	}
	return f.options
}

// HelpText returns the hint.
func (f *Field) HelpText() string { return f.help }

// check validates a submitted value and returns a message, or "".
func (f *Field) check(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		if f.required && f.kind != "toggle" {
			return "wajib diisi"
		}
		return ""
	}
	switch f.kind {
	case "number", "money":
		n, err := strconv.ParseFloat(strings.ReplaceAll(v, ".", ""), 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return "harus angka"
		}
		if f.min != nil && n < *f.min {
			return fmt.Sprintf("minimal %v", *f.min)
		}
		if f.max != nil && n > *f.max {
			return fmt.Sprintf("maksimal %v", *f.max)
		}
	case "select":
		ok := false
		for _, o := range f.Choices() {
			ok = ok || o.Value == v
		}
		if !ok {
			return "pilihan tidak dikenal"
		}
	case "email":
		if !strings.Contains(v, "@") || strings.ContainsAny(v, " <>") {
			return "harus alamat email"
		}
	default:
		n := float64(len([]rune(v)))
		if f.min != nil && n < *f.min {
			return fmt.Sprintf("minimal %v karakter", *f.min)
		}
		if f.max != nil && n > *f.max {
			return fmt.Sprintf("maksimal %v karakter", *f.max)
		}
	}
	return ""
}

// Filter narrows the list.
type Filter struct {
	Col     string
	label   string
	options []Option
}

// SelectFilter filters by one of the values.
func SelectFilter(col string, values ...string) *Filter {
	f := &Filter{Col: col}
	for _, v := range values {
		f.options = append(f.options, Option{v, title(v)})
	}
	return f
}

// Label sets the label.
func (f *Filter) Label(s string) *Filter { f.label = s; return f }

// Heading returns the label.
func (f *Filter) Heading() string {
	if f.label != "" {
		return f.label
	}
	return title(f.Col)
}

// Choices returns the options.
func (f *Filter) Choices() []Option { return f.options }

// ---- reflection helpers: read and write a model's db columns ----

func fieldByCol(v reflect.Value, col string) (reflect.Value, bool) {
	v = reflect.Indirect(v)
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("db")
		if tag == "" && f.Anonymous && f.Type.Kind() == reflect.Struct && f.Type != reflect.TypeOf(time.Time{}) {
			if fv, ok := fieldByCol(v.Field(i), col); ok {
				return fv, true
			}
			continue
		}
		if tag == col {
			return v.Field(i), true
		}
	}
	return reflect.Value{}, false
}

func hasCol(t reflect.Type, col string) bool {
	_, ok := fieldByCol(reflect.New(t).Elem(), col)
	return ok
}

func getString(v reflect.Value, col string) string {
	f, ok := fieldByCol(v, col)
	if !ok {
		return ""
	}
	if f.Kind() == reflect.Pointer {
		if f.IsNil() {
			return ""
		}
		f = f.Elem()
	}
	switch x := f.Interface().(type) {
	case time.Time:
		if x.IsZero() {
			return ""
		}
		return x.Format("2006-01-02")
	case bool:
		if x {
			return "1"
		}
		return ""
	}
	return fmt.Sprint(f.Interface())
}

func setString(v reflect.Value, col, s string) error {
	f, ok := fieldByCol(v, col)
	if !ok {
		return fmt.Errorf("panel: %s has no column %q", v.Type().Name(), col)
	}
	s = strings.TrimSpace(s)
	if f.Kind() == reflect.Pointer {
		if s == "" {
			f.SetZero()
			return nil
		}
		p := reflect.New(f.Type().Elem())
		if err := assign(p.Elem(), s); err != nil {
			return err
		}
		f.Set(p)
		return nil
	}
	return assign(f, s)
}

func assign(f reflect.Value, s string) error {
	switch f.Kind() {
	case reflect.String:
		f.SetString(s)
	case reflect.Bool:
		f.SetBool(s == "1" || s == "on" || s == "true")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if s == "" {
			f.SetInt(0)
			return nil
		}
		n, err := strconv.ParseInt(strings.ReplaceAll(s, ".", ""), 10, 64)
		if err != nil {
			return err
		}
		if f.OverflowInt(n) {
			return strconv.ErrRange
		}
		f.SetInt(n)
	case reflect.Float32, reflect.Float64:
		if s == "" {
			f.SetFloat(0)
			return nil
		}
		n, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
		if err != nil {
			return err
		}
		if math.IsNaN(n) || math.IsInf(n, 0) || f.OverflowFloat(n) {
			return strconv.ErrRange
		}
		f.SetFloat(n)
	case reflect.Struct:
		if f.Type() == reflect.TypeOf(time.Time{}) {
			if s == "" {
				f.SetZero()
				return nil
			}
			t, err := time.Parse("2006-01-02", s)
			if err != nil {
				return err
			}
			f.Set(reflect.ValueOf(t))
		}
	default:
		return fmt.Errorf("panel: cannot set %s", f.Type())
	}
	return nil
}

func title(s string) string {
	s = strings.TrimSuffix(s, "_id")
	parts := strings.Split(strings.ReplaceAll(s, ".", "_"), "_")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}
