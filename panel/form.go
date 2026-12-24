package panel

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/seo"
	"github.com/Ardiputra614/arves-go/validate"
	"github.com/Ardiputra614/arves-go/web"
)

type fieldView struct {
	*Field
	Value, Error string
	Link         string // where the current file can be opened
	Preview      string // the current picture, when it is on this site
	Accept       string
}

func (p *Panel) fieldViews(fields []*Field, values, errs map[string]string) []fieldView {
	out := make([]fieldView, 0, len(fields))
	for _, f := range fields {
		v := fieldView{Field: f, Value: values[f.Col], Error: errs[f.Col]}
		if f.kind == "money" && v.Error == "" {
			v.Value = strings.Replace(v.Value, ".", ",", 1) // rupiah decimals
		}
		if f.isFile() {
			v.Accept = strings.Join(f.types, ",")
			if v.Value != "" {
				v.Link = p.disk.URL(v.Value)
				// The panel's CSP only shows pictures from this site.
				if f.kind == "image" && strings.HasPrefix(v.Link, "/") && !strings.HasPrefix(v.Link, "//") {
					v.Preview = v.Link
				}
			}
		}
		out = append(out, v)
	}
	return out
}

func hasFiles(fields []*Field) bool {
	for _, f := range fields {
		if f.isFile() {
			return true
		}
	}
	return false
}

func uploaded(c *web.Context, col string) bool {
	m := c.Request.MultipartForm
	return m != nil && len(m.File[col]) > 0 && m.File[col][0].Filename != ""
}

// readForm reads and checks the submitted fields. current gives the stored
// name of a file field: a browser cannot choose it, it can only upload a new
// file or tick "remove".
func readForm(c *web.Context, fields []*Field, current func(col string) string) (values, errs map[string]string, err error) {
	ct, _, _ := mime.ParseMediaType(c.Request.Header.Get("Content-Type"))
	if ct == "multipart/form-data" {
		err = c.Request.ParseMultipartForm(8 << 20)
	} else {
		err = c.Request.ParseForm()
	}
	if err != nil {
		return nil, nil, web.Abort(http.StatusBadRequest, "the form could not be read")
	}
	values, errs = map[string]string{}, map[string]string{}
	last := func(name string) string {
		if vals := c.Request.PostForm[name]; len(vals) > 0 {
			return strings.ReplaceAll(vals[len(vals)-1], "\r\n", "\n") // a toggle sends a hidden "" first, then "1" when on
		}
		return ""
	}
	for _, f := range fields {
		if f.isFile() {
			values[f.Col] = current(f.Col)
			if uploaded(c, f.Col) {
				continue
			}
			if last(f.Col+"__remove") == "1" {
				values[f.Col] = ""
			}
			if f.required && values[f.Col] == "" {
				errs[f.Col] = "wajib diisi"
			}
			continue
		}
		values[f.Col] = last(f.Col)
		if f.from != "" && strings.TrimSpace(values[f.Col]) == "" {
			values[f.Col] = seo.Slug(last(f.from))
		}
		if msg := f.check(values[f.Col]); msg != "" {
			errs[f.Col] = msg
		} else if f.kind == "number" || f.kind == "money" {
			values[f.Col] = f.number(values[f.Col])
		}
	}
	return values, errs, nil
}

var uploadMessages = map[string]string{
	"is too large":                        "file terlalu besar",
	"is empty":                            "file kosong",
	"has a file type that is not allowed": "jenis file tidak diizinkan",
	"could not be read":                   "file tidak bisa dibaca",
}

// storeFiles saves the new uploads and puts their names in values. It returns
// what it stored, so a failed save can be cleaned up. When one file is
// refused, none is kept and values are left as they were.
func (p *Panel) storeFiles(c *web.Context, fields []*Field, values, errs map[string]string) (stored []string, err error) {
	names := map[string]string{}
	for _, f := range fields {
		if !f.isFile() || !uploaded(c, f.Col) {
			continue
		}
		name, err := c.StoreUpload(f.Col, p.disk, f.dir, web.UploadRules{MaxSize: f.maxSize, Types: f.types})
		var refused validate.Errors
		if errors.As(err, &refused) {
			msg := strings.Join(refused[f.Col], ", ")
			if m, ok := uploadMessages[msg]; ok {
				msg = m
			}
			errs[f.Col] = msg
			continue
		}
		if err != nil {
			p.discard(stored)
			return nil, err
		}
		stored = append(stored, name)
		names[f.Col] = name
	}
	if len(errs) > 0 {
		p.discard(stored)
		return nil, nil
	}
	for col, name := range names {
		values[col] = name
	}
	return stored, nil
}

// discard removes uploads of a form that was not saved.
func (p *Panel) discard(names []string) {
	for _, n := range names {
		_ = p.disk.Delete(n)
	}
}

// inline are the types a browser may show from the private disk; anything
// else is downloaded.
var inline = map[string]string{
	".jpg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp", ".pdf": "application/pdf",
}

// file serves an upload from the default private disk, to panel users only.
func (p *Panel) file(c *web.Context) error {
	name := c.Param("*")
	f, err := p.disk.Open(name)
	if err != nil {
		return web.Abort(http.StatusNotFound, "file not found")
	}
	defer f.Close()
	file, ok := f.(*os.File)
	if !ok {
		return web.Abort(http.StatusNotFound, "file not found")
	}
	if st, err := file.Stat(); err != nil || st.IsDir() {
		return web.Abort(http.StatusNotFound, "file not found")
	}
	kind := inline[path.Ext(name)]
	if kind == "" {
		kind = "application/octet-stream"
		c.SetHeader("Content-Disposition", "attachment")
	}
	c.SetHeader("Content-Type", kind)
	c.SetHeader("X-Content-Type-Options", "nosniff")
	c.SetHeader("Cache-Control", "private, max-age=300")
	http.ServeContent(c.Response, c.Request, "", time.Time{}, file)
	return nil
}
