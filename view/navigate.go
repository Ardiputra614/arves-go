package view

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"html/template"
	"net/http"
	"path"
	"time"
)

// NavigatePath is the folder, under the asset prefix, that serves the files of
// {{arves_navigate}}.
const NavigatePath = "/_arves"

//go:embed assets/navigate.js assets/navigate.css
var navigateFiles embed.FS

type navigateFile struct {
	body         []byte
	version, typ string
}

var navigate = map[string]navigateFile{
	"navigate.js":  readNavigate("navigate.js", "text/javascript; charset=utf-8"),
	"navigate.css": readNavigate("navigate.css", "text/css; charset=utf-8"),
}

func readNavigate(name, typ string) navigateFile {
	body, err := navigateFiles.ReadFile("assets/" + name)
	if err != nil {
		panic(err) // the file is embedded, so this cannot happen
	}
	sum := sha256.Sum256(body)
	return navigateFile{body: body, version: hex.EncodeToString(sum[:6]), typ: typ}
}

// NavigateHandler serves navigate.js and navigate.css. foundation mounts it at
// the asset prefix + NavigatePath; only apps that build the engine themselves
// need to mount it.
func NavigateHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(r.URL.Path)
		f, ok := navigate[name]
		if !ok || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			http.NotFound(w, r)
			return
		}
		cache := "public, max-age=3600"
		if r.URL.Query().Get("v") == f.version {
			cache = "public, max-age=31536000, immutable"
		}
		w.Header().Set("Content-Type", f.typ)
		w.Header().Set("Cache-Control", cache)
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(f.body))
	})
}

// navigateTags is the {{arves_navigate}} helper: it turns on page changes
// without a full reload for every page that has these tags in its <head>.
// The version in the URL changes with the framework, so browsers pick up
// fixes right after an upgrade.
func (e *Engine) navigateTags() template.HTML {
	base := template.HTMLEscapeString(e.opt.AssetPrefix + NavigatePath)
	return template.HTML(`<link rel="stylesheet" href="` + base + `/navigate.css?v=` + navigate["navigate.css"].version + `">` +
		`<script src="` + base + `/navigate.js?v=` + navigate["navigate.js"].version + `" defer></script>`)
}
