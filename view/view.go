// Package view renders HTML pages from resources/views with Go's html/template,
// which escapes data automatically, so user input cannot inject scripts.
//
// Folder layout:
//
//	resources/views/
//	    layouts/app.html       the page frame, calls {{template "content" .}}
//	    components/card.html   reusable parts, used as {{template "components/card" .}}
//	    home.html              a page, rendered with c.View("home", data)
//	    products/show.html     a page, rendered with c.View("products/show", data)
//
// A page uses layouts/app.html when it exists. To pick another layout, start the
// page with {{/* layout: admin */}}. Use {{/* layout: none */}} for no layout.
package view

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/lang"
)

// Options changes how the engine works.
type Options struct {
	// Reload reads files again on every render. Turn it on while coding.
	Reload bool
	// URL builds links for the route helper. foundation fills it in.
	URL func(name string, params ...any) (string, error)
	// Location is the time zone for the date helpers. Default UTC.
	Location *time.Location
	// AssetPrefix is where public files are served. Default "/assets".
	AssetPrefix string
	// Dir is the folder name shown in error messages. Default "resources/views".
	Dir string
	// Funcs adds your own template helpers.
	Funcs template.FuncMap
	// Assets is the public folder. The asset helper adds a version of each
	// file to its link, and the vite helper reads build/.vite/manifest.json.
	Assets fs.FS
}

// Engine renders views. It is safe for use by many requests at once.
type Engine struct {
	fs    fs.FS
	opt   Options
	mu    sync.RWMutex
	cache map[string]*template.Template
	// versions remembers the version of each public file.
	versions sync.Map
}

// New makes an engine that reads views from fsys.
func New(fsys fs.FS, opt Options) *Engine {
	if opt.Location == nil {
		opt.Location = time.UTC
	}
	if opt.AssetPrefix == "" {
		opt.AssetPrefix = "/assets"
	}
	if opt.Dir == "" {
		opt.Dir = "resources/views"
	}
	return &Engine{fs: fsys, opt: opt, cache: map[string]*template.Template{}}
}

// SetURL sets the link builder for the route helper.
func (e *Engine) SetURL(fn func(name string, params ...any) (string, error)) {
	e.mu.Lock()
	e.opt.URL = fn
	e.cache = map[string]*template.Template{}
	e.mu.Unlock()
}

// Render writes the page name with data to w. Nothing is written on error.
func (e *Engine) Render(w io.Writer, name string, data any) error {
	t, entry, err := e.load(name)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, entry, data); err != nil {
		return e.wrap("ARV-VIEW-003", err)
	}
	_, err = buf.WriteTo(w)
	return err
}

var layoutLine = regexp.MustCompile(`^\s*\{\{/\*\s*layout:\s*([\w/-]+)\s*\*/\}\}`)

func (e *Engine) load(name string) (*template.Template, string, error) {
	name = strings.TrimSuffix(strings.TrimPrefix(name, "/"), ".html")
	if !e.opt.Reload {
		e.mu.RLock()
		t, ok := e.cache[name]
		e.mu.RUnlock()
		if ok {
			return t, entryOf(t, name), nil
		}
	}
	file := name + ".html"
	src, err := fs.ReadFile(e.fs, file)
	if err != nil {
		return nil, "", errs.New("ARV-VIEW-001", name, path.Join(e.opt.Dir, file))
	}
	layout, explicit := "app", false
	if m := layoutLine.FindSubmatch(src); m != nil {
		layout, explicit = string(m[1]), true
	}

	t := template.New(file).Funcs(e.funcs()).Option("missingkey=error")
	if _, err := t.Parse(string(src)); err != nil {
		return nil, "", e.wrap("ARV-VIEW-002", err)
	}
	if err := e.parseComponents(t); err != nil {
		return nil, "", err
	}
	entry := file
	if layout != "none" {
		lfile := "layouts/" + layout + ".html"
		lsrc, err := fs.ReadFile(e.fs, lfile)
		switch {
		case err == nil:
			if _, err := t.New(lfile).Parse(string(lsrc)); err != nil {
				return nil, "", e.wrap("ARV-VIEW-002", err)
			}
			if _, err := t.New("content").Parse(`{{template "` + file + `" .}}`); err != nil {
				return nil, "", err
			}
			entry = lfile
		case explicit:
			return nil, "", errs.New("ARV-VIEW-004", layout, layout).At(path.Join(e.opt.Dir, file), 1)
		}
	}
	if !e.opt.Reload {
		e.mu.Lock()
		e.cache[name] = t
		e.mu.Unlock()
	}
	return t, entry, nil
}

func entryOf(t *template.Template, name string) string {
	for _, l := range t.Templates() {
		if strings.HasPrefix(l.Name(), "layouts/") {
			return l.Name()
		}
	}
	return name + ".html"
}

func (e *Engine) parseComponents(t *template.Template) error {
	files, err := fs.Glob(e.fs, "components/*.html")
	if err != nil {
		return err
	}
	sub, _ := fs.Glob(e.fs, "components/*/*.html")
	for _, f := range append(files, sub...) {
		src, err := fs.ReadFile(e.fs, f)
		if err != nil {
			return err
		}
		if _, err := t.New(strings.TrimSuffix(f, ".html")).Parse(string(src)); err != nil {
			return e.wrap("ARV-VIEW-002", err)
		}
	}
	return nil
}

// template errors look like: template: home.html:3:12: executing ... : message
var tplErr = regexp.MustCompile(`template: ([^:]+):(\d+)(?::\d+)?: (.*)`)
var undefinedFn = regexp.MustCompile(`function "([^"]+)" not defined`)

func (e *Engine) wrap(code string, err error) error {
	var arv *errs.Error
	if errors.As(err, &arv) {
		return err
	}
	msg := err.Error()
	file, line := "", 0
	if m := tplErr.FindStringSubmatch(msg); m != nil {
		file = path.Join(e.opt.Dir, m[1])
		fmt.Sscan(m[2], &line)
		msg = m[3]
		if i := strings.LastIndex(msg, "\": "); i >= 0 && strings.HasPrefix(msg, "executing") {
			msg = msg[i+3:]
		}
	}
	if m := undefinedFn.FindStringSubmatch(msg); m != nil {
		return errs.New("ARV-VIEW-007", m[1]).At(file, line).Wrap(err)
	}
	return errs.New(code, msg).At(file, line).Wrap(err)
}

func (e *Engine) funcs() template.FuncMap {
	loc := e.opt.Location
	fm := template.FuncMap{
		"asset": e.asset,
		"route": func(name string, params ...any) (string, error) {
			if e.opt.URL == nil {
				return "", errs.New("ARV-ROUTE-002", name)
			}
			return e.opt.URL(name, params...)
		},
		"rupiah": Rupiah,
		"date": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return Date(t.In(loc), errs.Lang(), false)
		},
		"datetime": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return Date(t.In(loc), errs.Lang(), false) + t.In(loc).Format(" 15:04")
		},
		"date_long": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return Date(t.In(loc), errs.Lang(), true)
		},
		"dict":           Dict,
		"vite":           e.vite,
		"arves_navigate": e.navigateTags,
		"t":              func(key string, args ...any) string { return lang.T(errs.Lang(), key, args...) },
		"seo_tags": func(data any) template.HTML {
			if m, ok := lookup(data, "SEO").(interface{ Tags() template.HTML }); ok {
				return m.Tags()
			}
			return template.HTML("<title>" + template.HTMLEscapeString(str(lookup(data, "Title"))) + "</title>")
		},
		"csrf_field": func(data any) template.HTML {
			return template.HTML(`<input type="hidden" name="_token" value="` + template.HTMLEscapeString(str(lookup(data, "_csrf"))) + `">`)
		},
		"csrf_token": func(data any) string { return str(lookup(data, "_csrf")) },
		"old": func(data any, field string, def ...any) any {
			if m, ok := lookup(data, "_old").(map[string]any); ok {
				if v, ok := m[field]; ok {
					return v
				}
			}
			if len(def) > 0 {
				return def[0]
			}
			return ""
		},
		"error": func(data any, field string) string {
			if m, ok := lookup(data, "_errors").(map[string][]string); ok && len(m[field]) > 0 {
				return m[field][0]
			}
			return ""
		},
		"has_errors": func(data any) bool {
			m, _ := lookup(data, "_errors").(map[string][]string)
			return len(m) > 0
		},
		"flash": func(data any, key string) any {
			if m, ok := lookup(data, "_flash").(map[string]any); ok {
				return m[key]
			}
			return nil
		},
		"upper": strings.ToUpper,
		"lower": strings.ToLower,
	}
	for k, v := range e.opt.Funcs {
		fm[k] = v
	}
	return fm
}

// asset is the {{asset "app.css"}} helper. The link ends in ?v= with a hash of
// the file, so browsers fetch the new file right after a deploy instead of
// keeping the cached one next to the new HTML.
// Asset is the address of a public file with its version, as the asset helper
// writes it, for code that builds pages outside these views.
func (e *Engine) Asset(p string) string { return e.asset(p) }

func (e *Engine) asset(p string) string {
	name := strings.TrimPrefix(p, "/")
	link := e.opt.AssetPrefix + "/" + name
	if e.opt.Assets == nil {
		return link
	}
	if v, ok := e.versions.Load(name); ok && !e.opt.Reload {
		return link + v.(string)
	}
	data, err := fs.ReadFile(e.opt.Assets, name)
	if err != nil {
		return link // not a file we can read; leave the link as written
	}
	sum := sha256.Sum256(data)
	version := "?v=" + hex.EncodeToString(sum[:4])
	e.versions.Store(name, version)
	return link + version
}

// vite prints the script and style tags for a Vite entry such as
// "frontend/main.js". With VITE_DEV_URL set it points at the dev server.
func (e *Engine) vite(entry string) (template.HTML, error) {
	if dev := strings.TrimSuffix(os.Getenv("VITE_DEV_URL"), "/"); dev != "" {
		return template.HTML(`<script type="module" src="` + dev + `/@vite/client"></script>` +
			`<script type="module" src="` + dev + "/" + template.HTMLEscapeString(entry) + `"></script>`), nil
	}
	if e.opt.Assets == nil {
		return "", fmt.Errorf("vite: no public folder given to the view engine")
	}
	raw, err := fs.ReadFile(e.opt.Assets, "build/.vite/manifest.json")
	if err != nil {
		return "", fmt.Errorf("vite: run npm run build first (public/build/.vite/manifest.json is missing)")
	}
	var manifest map[string]struct {
		File string   `json:"file"`
		CSS  []string `json:"css"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", err
	}
	m, ok := manifest[entry]
	if !ok {
		return "", fmt.Errorf("vite: %q is not in the manifest", entry)
	}
	base := e.opt.AssetPrefix + "/build/"
	var b strings.Builder
	for _, c := range m.CSS {
		b.WriteString(`<link rel="stylesheet" href="` + template.HTMLEscapeString(base+c) + `">`)
	}
	b.WriteString(`<script type="module" src="` + template.HTMLEscapeString(base+m.File) + `"></script>`)
	return template.HTML(b.String()), nil
}

func lookup(data any, key string) any {
	if m, ok := data.(map[string]any); ok {
		return m[key]
	}
	return nil
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// Rupiah formats a number as Indonesian rupiah, for example Rp1.250.000.
func Rupiah(v any) string {
	var n int64
	switch x := v.(type) {
	case int:
		n = int64(x)
	case int32:
		n = int64(x)
	case int64:
		n = x
	case uint:
		n = int64(x)
	case float64:
		n = int64(x)
	case float32:
		n = int64(x)
	default:
		return fmt.Sprint(v)
	}
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-Rp" + b.String()
	}
	return "Rp" + b.String()
}

// Dict builds a map for passing several values to a component:
// {{template "components/card" dict "Title" "Halo" "Body" .Text}}
func Dict(kv ...any) (map[string]any, error) {
	if len(kv)%2 != 0 {
		return nil, fmt.Errorf("dict needs pairs of key and value")
	}
	m := make(map[string]any, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict key %v is not text", kv[i])
		}
		m[k] = kv[i+1]
	}
	return m, nil
}
