package panel

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/validate"
)

// Column is one column of the list table.
type Column struct {
	Col        string
	label      string
	kind       string // text, money, badge, date, bool
	searchable bool
	sortable   bool
	format     func(raw string) string
	compute    func(ctx context.Context, ids []int64) (map[int64]string, error)
}

// Computed is a column that the table does not have, such as the number of
// products in a category. fn gets the ids of all rows shown and answers the
// text of each, so one query is enough. It cannot be searched or sorted.
func Computed(label string, fn func(ctx context.Context, ids []int64) (map[int64]string, error)) *Column {
	return &Column{label: label, kind: "text", compute: fn}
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

// Format changes the text shown for a stored value, for example the name of a
// category instead of its id. A badge keeps its colour from the stored value.
func (c *Column) Format(fn func(raw string) string) *Column { c.format = fn; return c }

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
	delOld   bool     // file and image: remove the file that was replaced
	rows     int
	section  string
	def      func() string
	from     string // slug: column to make it from
	unique   bool
	rule     func(v string) string
	whole    bool // number, money: the column holds whole numbers
	local    bool // date: midnight in the app's time zone
}

func field(col, kind string) *Field { return &Field{Col: col, kind: kind} }

// SlugInput is the URL part of a record. Left empty, it is made from the
// column from: SlugInput("slug", "title"). Add Unique, and a unique index in
// the migration.
func SlugInput(col, from string) *Field {
	f := field(col, "text")
	f.from = from
	f.rule = func(v string) string {
		if validate.Slug(v) {
			return ""
		}
		return "pakai huruf kecil, angka, dan tanda hubung, misalnya kopi-susu"
	}
	return f
}

// URLInput is a full web address that starts with https://.
func URLInput(col string) *Field {
	f := field(col, "url")
	f.rule = func(v string) string {
		u, err := url.Parse(v)
		if err == nil && u.Scheme == "https" && u.Host != "" && !strings.ContainsAny(v, " \"'<>") {
			return ""
		}
		return "isi alamat lengkap yang diawali https://"
	}
	return f
}

// TextInput is a one-line text input.
func TextInput(col string) *Field { return field(col, "text") }

// EmailInput is an email input.
func EmailInput(col string) *Field { return field(col, "email") }

// NumberInput is a number input. Decimals may be typed as 2,5 or 2.5.
func NumberInput(col string) *Field { return field(col, "number") }

// MoneyInput is a rupiah input that accepts 125.000 and 1.250,50.
func MoneyInput(col string) *Field { return field(col, "money") }

// Textarea is a multi-line text input.
func Textarea(col string) *Field { return field(col, "textarea") }

// DateInput is a date input for a column that holds a plain date. Add Local
// when the column holds a moment.
func DateInput(col string) *Field { return field(col, "date") }

// Local makes a DateInput mean midnight in APP_TIMEZONE instead of a plain
// date. Use it for columns that are compared with the clock, such as
// valid_from.
func (f *Field) Local() *Field { f.local = true; return f }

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

// DeleteOld removes the stored file when it is replaced, removed from the
// record, or when the record itself is deleted for good. Leave it out when
// old records elsewhere still show the file.
func (f *Field) DeleteOld() *Field { f.delOld = true; return f }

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

// Rows sets the height of a textarea.
func (f *Field) Rows(n int) *Field { f.rows = n; return f }

// Section starts a group with this heading above the field.
func (f *Field) Section(heading string) *Field { f.section = heading; return f }

// Default fills in the value of a new record.
func (f *Field) Default(v string) *Field { f.def = func() string { return v }; return f }

// DefaultFrom is Default for a value that changes, such as today's date.
func (f *Field) DefaultFrom(fn func() string) *Field { f.def = fn; return f }

// Unique refuses a value that another record already has, deleted records
// included. Keep a unique index in the migration too: two people can save at
// the same moment.
func (f *Field) Unique() *Field { f.unique = true; return f }

// Rule adds your own check of a filled-in value. It returns a message, or ""
// when the value is right. To compare several fields, use Resource.Check.
func (f *Field) Rule(fn func(v string) string) *Field { f.rule = fn; return f }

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

// SectionTitle returns the heading set with Section.
func (f *Field) SectionTitle() string { return f.section }

// RowCount returns the height of a textarea.
func (f *Field) RowCount() int { return max(f.rows, 4) }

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
		v = f.number(v)
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return "harus angka"
		}
		if f.whole && strings.Contains(v, ".") {
			return "harus bilangan bulat"
		}
		if f.min != nil && n < *f.min {
			return "minimal " + strconv.FormatFloat(*f.min, 'f', -1, 64)
		}
		if f.max != nil && n > *f.max {
			return "maksimal " + strconv.FormatFloat(*f.max, 'f', -1, 64)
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
	if f.rule != nil {
		return f.rule(v)
	}
	return ""
}

// thousands matches a number written with dots between the thousands.
var thousands = regexp.MustCompile(`^-?\d{1,3}(\.\d{3})+(,\d+)?$`)

// number turns what was typed into the number Go and SQL write: 125.000
// becomes 125000 and 2,5 becomes 2.5. In a column with decimals, 1.500 in a
// NumberInput stays one and a half; rupiah are always 1500.
func (f *Field) number(v string) string {
	v = strings.TrimSpace(v)
	if (f.kind == "money" || f.whole) && thousands.MatchString(v) {
		v = strings.ReplaceAll(v, ".", "")
	}
	return strings.Replace(v, ",", ".", 1)
}

// Filter narrows the list.
type Filter struct {
	Col     string
	label   string
	options []Option
	load    func() []Option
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

// Options replaces the choices, for labels that differ from values.
func (f *Filter) Options(o ...Option) *Filter { f.options = o; return f }

// OptionsFrom loads the choices each time the list is shown.
func (f *Filter) OptionsFrom(fn func() []Option) *Filter { f.load = fn; return f }

// Choices returns the options.
func (f *Filter) Choices() []Option {
	if f.load != nil {
		return f.load()
	}
	return f.options
}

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

// isWhole reports whether the column holds whole numbers.
func isWhole(t reflect.Type, col string) bool {
	f, ok := fieldByCol(reflect.New(t).Elem(), col)
	if !ok {
		return false
	}
	ft := f.Type()
	if ft.Kind() == reflect.Pointer {
		ft = ft.Elem()
	}
	return ft.Kind() >= reflect.Int && ft.Kind() <= reflect.Uint64
}

// getString reads a column as text. A moment gives its day in UTC; see dayIn.
func getString(v reflect.Value, col string) string { return textIn(v, col, time.UTC) }

// dayIn is the date of t for someone in loc. A plain date is midnight UTC and
// is the same day everywhere.
func dayIn(t time.Time, loc *time.Location) string {
	if u := t.UTC(); u.Hour() == 0 && u.Minute() == 0 && u.Second() == 0 && u.Nanosecond() == 0 {
		return u.Format("2006-01-02")
	}
	return t.In(loc).Format("2006-01-02")
}

func textIn(v reflect.Value, col string, loc *time.Location) string {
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
		return dayIn(x, loc)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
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
		n, err := strconv.ParseInt(s, 10, 64)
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
		n, err := strconv.ParseFloat(s, 64)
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

// atMidnight moves a plain date to midnight in loc.
func atMidnight(v reflect.Value, loc *time.Location) {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if t, ok := v.Interface().(time.Time); ok && !t.IsZero() {
		v.Set(reflect.ValueOf(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).UTC()))
	}
}
