package storage

import (
	"mime"
	"net/http"
	"path"
	"strings"
)

// Public serves the files of a local disk to visitors, for example uploaded
// pictures under /uploads:
//
//	disk := storage.Local{Root: "storage/uploads", BaseURL: "/uploads"}
//	r.Mount("/uploads", http.StripPrefix("/uploads", disk.Public()))
//
// Only pictures, video, audio and PDF open in the browser. Anything else,
// SVG and HTML included, is sent as a download, so an uploaded file can never
// run as a page of your site. Folders are not listed and hidden files are not
// served. Uploads get random names, so browsers may keep them for a year.
func (l Local) Public() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p, err := rel(r.URL.Path)
		if err != nil || strings.HasPrefix(p, ".") || strings.Contains(p, "/.") {
			http.NotFound(w, r)
			return
		}
		rt, err := l.root()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer rt.Close()
		f, err := rt.Open(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		ct := mime.TypeByExtension(strings.ToLower(path.Ext(p)))
		if !opensInBrowser(ct) {
			ct = "application/octet-stream"
			h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(p)}))
		}
		h.Set("Content-Type", ct)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeContent(w, r, "", st.ModTime(), f)
	})
}

func opensInBrowser(ct string) bool {
	t, _, _ := strings.Cut(ct, ";")
	return t == "application/pdf" || strings.HasPrefix(t, "video/") || strings.HasPrefix(t, "audio/") ||
		strings.HasPrefix(t, "image/") && t != "image/svg+xml"
}
