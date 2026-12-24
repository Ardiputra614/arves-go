package panel

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/validate"
	"github.com/Ardiputra614/arves-go/view"
	"github.com/Ardiputra614/arves-go/web"
)

// Resource is one model in the panel: its list, filters and form.
type Resource[T any] struct {
	Slug     string // URL part; default the table name, for example "products"
	Label    string // plural, for the menu: "Produk"
	Singular string // for buttons: "Produk"
	Icon     string // icon name: package, users, receipt, folder, chart, settings
	Table    []*Column
	Filters  []*Filter
	Form     []*Field
	PerPage  int                                           // default 15
	DB       *database.DB                                  // default app.DB
	Scope    func(q *database.Query[T]) *database.Query[T] // optional: limit what the panel shows and changes
	OrderBy  []string                                      // first order of the list, "-" for descending; default "-id"

	// Check looks at the whole record before it is saved, after every field
	// was right on its own. Return the mistakes by column:
	//
	//	return validate.Errors{"ends_on": {"harus setelah tanggal mulai"}}, nil
	Check func(ctx context.Context, item *T) (validate.Errors, error)
	// CanDelete may refuse to delete a record: return panel.Refuse with the
	// reason, which the user sees.
	CanDelete func(ctx context.Context, item T) error
	// ViewURL is the public page of a record, linked in its menu. "" hides
	// the link.
	ViewURL func(item T) string

	typ   reflect.Type
	soft  bool
	panel *Panel
}

// Refuse is an error whose text the user of the panel sees.
func Refuse(reason string) error { return refusal(reason) }

type refusal string

func (r refusal) Error() string { return string(r) }

// Add registers a resource in the panel.
func Add[T any](p *Panel, r Resource[T]) {
	var zero T
	r.typ = reflect.TypeOf(zero)
	r.soft = hasCol(r.typ, "deleted_at")
	if r.Slug == "" {
		r.Slug = tableOf(r.typ)
	}
	if r.Label == "" {
		r.Label = title(r.Slug)
	}
	if r.Singular == "" {
		r.Singular = r.Label
	}
	if r.PerPage <= 0 {
		r.PerPage = 15
	}
	for _, f := range r.Form {
		f.whole = isWhole(r.typ, f.Col)
	}
	r.panel = p
	p.resources = append(p.resources, &r)
}

func tableOf(t reflect.Type) string {
	if tb, ok := reflect.New(t).Interface().(database.Tabler); ok {
		return tb.TableName()
	}
	return strings.ToLower(t.Name()) + "s"
}

func (r *Resource[T]) info() resInfo {
	return resInfo{Slug: r.Slug, Label: r.Label, Singular: r.Singular, Icon: r.Icon}
}

func (r *Resource[T]) db() *database.DB {
	if r.DB != nil {
		return r.DB
	}
	return r.panel.App.DB
}

func (r *Resource[T]) zone() *time.Location { return r.panel.App.Config.Location() }

// query starts every read and every action on existing records, so Scope
// holds everywhere. Grouped keeps an OrWhere in Scope together: "id = ?"
// added later must narrow all of it.
func (r *Resource[T]) query() *database.Query[T] {
	q := database.For[T](r.db())
	if r.Scope != nil {
		q = r.Scope(q).Grouped()
	}
	return q
}

func (r *Resource[T]) mount(g *router.Router, p *Panel) {
	base := "/" + r.Slug
	g.Get(base, r.index).Name("panel." + r.Slug + ".index")
	g.Get(base+"/export.csv", r.export)
	g.Get(base+"/create", r.create)
	g.Post(base, r.store)
	g.Post(base+"/bulk-delete", r.bulkDelete)
	g.Get(base+"/{id}/edit", r.edit)
	g.Post(base+"/{id}", r.update)
	g.Post(base+"/{id}/delete", r.destroy)
	if r.soft {
		g.Post(base+"/{id}/restore", r.restore)
		g.Post(base+"/{id}/force-delete", r.forceDelete)
	}
}

func (r *Resource[T]) can(c *web.Context, action string) error {
	if !allowed(c, r.Slug+"."+action) {
		return web.Abort(http.StatusForbidden, "you are not allowed to do this")
	}
	return nil
}

func (r *Resource[T]) url(parts ...string) string {
	return r.panel.cfg.Path + "/" + r.Slug + strings.Join(parts, "")
}

func (r *Resource[T]) toast(c *web.Context, msg, to string) error {
	c.Session().Flash("panel_toast", msg)
	return c.Redirect(to)
}

// ---- list ----

type cell struct {
	Kind, Text, Raw string
}

type row struct {
	ID      int64
	Cells   []cell
	View    string
	Trashed bool
}

type sortLink struct {
	Heading, Href, Dir string
	Sortable, Active   bool
}

type filterView struct {
	Col, Heading, Value string
	Options             []Option
}

// filtered applies search, filters and the trashed choice from the query string.
func (r *Resource[T]) filtered(v url.Values) *database.Query[T] {
	q := r.query()
	if s := strings.TrimSpace(v.Get("q")); s != "" {
		var cols []string
		for _, col := range r.Table {
			if col.searchable {
				cols = append(cols, col.Col)
			}
		}
		q = q.WhereContains(s, cols...)
	}
	for _, f := range r.Filters {
		if val := v.Get("f_" + f.Col); val != "" {
			q = q.Where(f.Col, val)
		}
	}
	if r.soft {
		switch v.Get("trashed") {
		case "with":
			q = q.WithTrashed()
		case "only":
			q = q.OnlyTrashed()
		}
	}
	return q
}

func (r *Resource[T]) index(c *web.Context) error {
	if err := r.can(c, "view"); err != nil {
		return err
	}
	v := c.Request.URL.Query()
	q := r.filtered(v)
	sortCol, dir := v.Get("sort"), v.Get("dir")
	sortOK := false
	for _, col := range r.Table {
		sortOK = sortOK || (col.sortable && col.Col == sortCol)
	}
	if sortOK {
		q = q.OrderBy(sortCol, dir)
	} else if len(r.OrderBy) > 0 {
		for _, col := range r.OrderBy {
			q = q.OrderBy(col)
		}
	} else {
		q = q.OrderBy("-id")
	}
	pageN, _ := strconv.Atoi(v.Get("page"))
	page, err := q.Paginate(c.Context(), pageN, r.PerPage)
	if err != nil {
		return err
	}
	raws, err := r.raws(c.Context(), page.Items)
	if err != nil {
		return err
	}
	rows := make([]row, len(page.Items))
	for i, it := range page.Items {
		rv := reflect.ValueOf(it)
		id, _ := strconv.ParseInt(getString(rv, "id"), 10, 64)
		rw := row{ID: id, Trashed: r.soft && getString(rv, "deleted_at") != ""}
		for n, col := range r.Table {
			raw := raws[i][n]
			text := raw
			switch col.kind {
			case "money":
				n, _ := strconv.ParseFloat(raw, 64)
				text = view.Rupiah(n)
			case "bool":
				text = map[bool]string{true: "Ya", false: "Tidak"}[raw == "1" || raw == "true"]
			}
			if col.format != nil {
				text = col.format(raw)
			}
			rw.Cells = append(rw.Cells, cell{Kind: col.kind, Text: text, Raw: raw})
		}
		if r.ViewURL != nil && !rw.Trashed {
			rw.View = r.ViewURL(it)
		}
		rows[i] = rw
	}
	var heads []sortLink
	for _, col := range r.Table {
		sl := sortLink{Heading: col.Heading(), Sortable: col.sortable}
		if col.sortable {
			nv := cloneValues(v)
			nv.Set("sort", col.Col)
			nd := "asc"
			if sortCol == col.Col && dir != "desc" {
				nd = "desc"
			}
			nv.Set("dir", nd)
			nv.Del("page")
			sl.Href, sl.Active, sl.Dir = "?"+nv.Encode(), sortCol == col.Col, dir
		}
		heads = append(heads, sl)
	}
	var filters []filterView
	for _, f := range r.Filters {
		filters = append(filters, filterView{f.Col, f.Heading(), v.Get("f_" + f.Col), f.Choices()})
	}
	pageLink := func(n int) string {
		nv := cloneValues(v)
		nv.Set("page", strconv.Itoa(n))
		return "?" + nv.Encode()
	}
	data := web.Map{
		"Title": r.Label, "Res": r.info(), "Base": r.url(), "Heads": heads, "Rows": rows,
		"Filters": filters, "Q": v.Get("q"), "Trashed": v.Get("trashed"), "Soft": r.soft,
		"Page": page.Page, "LastPage": page.LastPage, "Total": page.Total,
		"PrevHref": pageLink(max(page.Page-1, 1)), "NextHref": pageLink(min(page.Page+1, page.LastPage)),
		"ExportHref": r.url("/export.csv?" + v.Encode()),
		"CanCreate":  allowed(c, r.Slug+".create"), "CanEdit": allowed(c, r.Slug+".update"), "CanDelete": allowed(c, r.Slug+".delete"),
	}
	return r.panel.page(c, "list", data)
}

// raws reads the columns of the list for these items, before Format.
func (r *Resource[T]) raws(ctx context.Context, items []T) ([][]string, error) {
	ids := make([]int64, len(items))
	out := make([][]string, len(items))
	for i, it := range items {
		ids[i], _ = strconv.ParseInt(getString(reflect.ValueOf(it), "id"), 10, 64)
		out[i] = make([]string, len(r.Table))
	}
	for n, col := range r.Table {
		var computed map[int64]string
		if col.compute != nil && len(ids) > 0 {
			var err error
			if computed, err = col.compute(ctx, ids); err != nil {
				return nil, err
			}
		}
		for i, it := range items {
			if col.compute != nil {
				out[i][n] = computed[ids[i]]
			} else {
				out[i][n] = textIn(reflect.ValueOf(it), col.Col, r.zone())
			}
		}
	}
	return out, nil
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, vals := range v {
		out[k] = append([]string{}, vals...)
	}
	return out
}

// export streams the filtered list as CSV, reading 500 rows at a time so big
// tables do not fill memory.
func (r *Resource[T]) export(c *web.Context) error {
	if err := r.can(c, "view"); err != nil {
		return err
	}
	q := r.filtered(c.Request.URL.Query())
	c.SetHeader("Content-Type", "text/csv; charset=utf-8")
	c.SetHeader("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(r.Slug, "/", "-")+`.csv"`)
	w := csv.NewWriter(c.Response)
	head := []string{"id"}
	for _, col := range r.Table {
		head = append(head, col.Heading())
	}
	w.Write(head)
	err := q.Chunk(c.Context(), 500, func(items []T) error {
		raws, err := r.raws(c.Context(), items)
		if err != nil {
			return err
		}
		for i, it := range items {
			line := []string{getString(reflect.ValueOf(it), "id")}
			for _, raw := range raws[i] {
				line = append(line, csvSafe(raw))
			}
			w.Write(line)
		}
		w.Flush()
		return w.Error()
	})
	w.Flush()
	return err
}

// csvSafe stops spreadsheet formula injection (=, +, -, @ at the start).
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// ---- form ----

func (r *Resource[T]) formPage(c *web.Context, item reflect.Value, id int64, values map[string]string, errs map[string]string) error {
	if values == nil {
		values = map[string]string{}
		for _, f := range r.Form {
			if item.IsValid() {
				values[f.Col] = textIn(item, f.Col, r.zone())
			} else if f.def != nil {
				values[f.Col] = f.def()
			}
		}
	}
	action, heading := r.url(), "Tambah "+strings.ToLower(r.Singular)
	if id != 0 {
		action, heading = r.url("/", strconv.FormatInt(id, 10)), "Ubah "+strings.ToLower(r.Singular)
	}
	if len(errs) > 0 {
		c.Status(http.StatusUnprocessableEntity)
	}
	return r.panel.page(c, "form", web.Map{
		"Title": heading, "Heading": heading, "Res": r.info(), "Base": r.url(), "Action": action,
		"Fields": r.panel.fieldViews(r.Form, values, errs), "HasErrors": len(errs) > 0,
		"Upload": hasFiles(r.Form), "ReadOnly": false,
	})
}

func (r *Resource[T]) create(c *web.Context) error {
	if err := r.can(c, "create"); err != nil {
		return err
	}
	return r.formPage(c, reflect.Value{}, 0, nil, nil)
}

func (r *Resource[T]) find(c *web.Context) (T, int64, error) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	q := r.query()
	if r.soft {
		q = q.WithTrashed()
	}
	item, err := q.Find(c.Context(), id)
	return item, id, err
}

// fill copies the submitted form into item and returns the values, the errors
// and the new uploads.
func (r *Resource[T]) fill(c *web.Context, item reflect.Value, id int64) (values, errs map[string]string, stored []string, err error) {
	values, errs, err = readForm(c, r.Form, func(col string) string { return getString(item, col) })
	if err != nil {
		return nil, nil, nil, err
	}
	set := func(f *Field) {
		if errs[f.Col] == "" {
			if err := setString(item, f.Col, values[f.Col]); err != nil {
				errs[f.Col] = "format salah"
			} else if v, ok := fieldByCol(item, f.Col); f.local && ok {
				atMidnight(v, r.zone())
			}
		}
	}
	for _, f := range r.Form {
		if !f.isFile() {
			set(f)
		}
	}
	for _, f := range r.Form {
		if !f.unique || errs[f.Col] != "" || values[f.Col] == "" {
			continue
		}
		v, _ := fieldByCol(item, f.Col)
		q := database.For[T](r.db()).Where(f.Col, v.Interface())
		if r.soft {
			q = q.WithTrashed()
		}
		if id != 0 {
			q = q.Where("id", "!=", id)
		}
		if taken, err := q.Exists(c.Context()); err != nil {
			return nil, nil, nil, err
		} else if taken {
			errs[f.Col] = "sudah dipakai " + strings.ToLower(r.Singular) + " lain"
		}
	}
	if len(errs) == 0 && r.Check != nil {
		found, err := r.Check(c.Context(), item.Addr().Interface().(*T))
		if err != nil {
			return nil, nil, nil, err
		}
		for col, msgs := range found {
			errs[col] = strings.Join(msgs, ", ")
		}
	}
	// Files are stored only when everything else is right.
	if len(errs) == 0 {
		if stored, err = r.panel.storeFiles(c, r.Form, values, errs); err != nil {
			return nil, nil, nil, err
		}
	}
	for _, f := range r.Form {
		if f.isFile() && len(errs) == 0 {
			set(f)
		}
	}
	if len(errs) > 0 {
		r.panel.discard(stored)
		for _, f := range r.Form {
			if f.isFile() {
				values[f.Col] = "" // a new upload was not kept
			}
		}
	}
	return values, errs, stored, nil
}

func (r *Resource[T]) store(c *web.Context) error {
	if err := r.can(c, "create"); err != nil {
		return err
	}
	var item T
	rv := reflect.ValueOf(&item).Elem()
	values, errs, stored, err := r.fill(c, rv, 0)
	if err != nil {
		return err
	}
	if len(errs) > 0 {
		return r.formPage(c, reflect.Value{}, 0, values, errs)
	}
	if err := database.For[T](r.db()).Create(c.Context(), &item); err != nil {
		r.panel.discard(stored)
		return err
	}
	id, _ := strconv.ParseInt(getString(rv, "id"), 10, 64)
	if err := r.changed(c, "create", id); err != nil {
		return err
	}
	return r.toast(c, r.Singular+" disimpan", r.url())
}

func (r *Resource[T]) edit(c *web.Context) error {
	if err := r.can(c, "update"); err != nil {
		return err
	}
	item, id, err := r.find(c)
	if err != nil {
		return err
	}
	return r.formPage(c, reflect.ValueOf(item), id, nil, nil)
}

func (r *Resource[T]) update(c *web.Context) error {
	if err := r.can(c, "update"); err != nil {
		return err
	}
	item, id, err := r.find(c)
	if err != nil {
		return err
	}
	rv := reflect.ValueOf(&item).Elem()
	old := map[string]string{}
	for _, f := range r.Form {
		if f.isFile() {
			old[f.Col] = getString(rv, f.Col)
		}
	}
	values, errs, stored, err := r.fill(c, rv, id)
	if err != nil {
		return err
	}
	if len(errs) > 0 {
		for col, name := range old {
			values[col] = name // still the saved file
		}
		return r.formPage(c, reflect.Value{}, id, values, errs)
	}
	if err := database.For[T](r.db()).Save(c.Context(), &item); err != nil {
		r.panel.discard(stored)
		return err
	}
	for _, f := range r.Form {
		if f.delOld && old[f.Col] != "" && old[f.Col] != getString(rv, f.Col) {
			r.panel.discard([]string{old[f.Col]})
		}
	}
	if err := r.changed(c, "update", id); err != nil {
		return err
	}
	return r.toast(c, r.Singular+" diperbarui", r.url())
}

// changed records what was done and tells the app (Config.Changed).
func (r *Resource[T]) changed(c *web.Context, action string, id int64) error {
	r.panel.record(c, action, r.Slug, id)
	return r.panel.changed(c.Context())
}

// remove deletes items, all or none: when CanDelete refuses one of them the
// others stay as well. forever skips the soft delete.
func (r *Resource[T]) remove(c *web.Context, items []T, forever bool) error {
	ctx := c.Context()
	ids := make([]any, len(items))
	var files []string
	for i, it := range items {
		if r.CanDelete != nil {
			if err := r.CanDelete(ctx, it); err != nil {
				return err
			}
		}
		rv := reflect.ValueOf(it)
		ids[i] = getString(rv, "id")
		for _, f := range r.Form {
			if name := getString(rv, f.Col); f.delOld && name != "" && (forever || !r.soft) {
				files = append(files, name)
			}
		}
	}
	q := r.query().WhereIn("id", ids...)
	var err error
	if forever {
		if r.soft {
			q = q.WithTrashed()
		}
		_, err = q.ForceDelete(ctx)
	} else {
		_, err = q.Delete(ctx)
	}
	if err == nil {
		r.panel.discard(files)
	}
	return err
}

// removed answers after remove: a refusal is shown to the user.
func (r *Resource[T]) removed(c *web.Context, err error, action string, id int64, msg, to string) error {
	var no refusal
	if errors.As(err, &no) {
		return r.toast(c, string(no), to)
	}
	if err != nil {
		return err
	}
	if err := r.changed(c, action, id); err != nil {
		return err
	}
	return r.toast(c, msg, to)
}

func (r *Resource[T]) destroy(c *web.Context) error {
	if err := r.can(c, "delete"); err != nil {
		return err
	}
	item, id, err := r.find(c)
	if err != nil {
		return err
	}
	msg := r.Singular + " dihapus"
	if r.soft {
		msg += ". Bisa dipulihkan dari filter Terhapus"
	}
	return r.removed(c, r.remove(c, []T{item}, false), "delete", id, msg, r.url())
}

func (r *Resource[T]) restore(c *web.Context) error {
	if err := r.can(c, "delete"); err != nil {
		return err
	}
	_, id, err := r.find(c) // inside Scope, like every other action
	if err != nil {
		return err
	}
	if _, err := r.query().Where("id", id).Restore(c.Context()); err != nil {
		return err
	}
	if err := r.changed(c, "restore", id); err != nil {
		return err
	}
	return r.toast(c, r.Singular+" dipulihkan", r.url())
}

func (r *Resource[T]) forceDelete(c *web.Context) error {
	if err := r.can(c, "delete"); err != nil {
		return err
	}
	item, id, err := r.find(c)
	if err != nil {
		return err
	}
	return r.removed(c, r.remove(c, []T{item}, true), "force-delete", id, r.Singular+" dihapus permanen", r.url("?trashed=only"))
}

func (r *Resource[T]) bulkDelete(c *web.Context) error {
	if err := r.can(c, "delete"); err != nil {
		return err
	}
	c.Request.ParseForm()
	var ids []any
	for _, s := range c.Request.PostForm["ids"] {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			ids = append(ids, n)
		}
	}
	if len(ids) == 0 {
		return r.toast(c, "Tidak ada yang dipilih", r.url())
	}
	items, err := r.query().WhereIn("id", ids...).Get(c.Context())
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return r.toast(c, "Tidak ada yang dihapus", r.url())
	}
	return r.removed(c, r.remove(c, items, false), "bulk-delete", 0, fmt.Sprintf("%d %s dihapus", len(items), strings.ToLower(r.Label)), r.url())
}
