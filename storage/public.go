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
// The tenants/ folder is not served unless PublicTenants is set: serve those
// files through a handler that checks the tenant.
func (l Local) Public() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p, err := rel(r.URL.Path)
		first, _, _ := strings.Cut(p, "/")
		if err != nil || strings.HasPrefix(p, ".") || strings.Contains(p, "/.") ||
			!l.PublicTenants && strings.EqualFold(first, "tenants") {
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
		ct := shown[strings.ToLower(path.Ext(p))]
		if ct == "" {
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

// shown lists what opens in the browser. It is fixed here, because the list
// of the operating system differs per server and a small image has none.
var shown = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif", ".ico": "image/x-icon", ".bmp": "image/bmp",
	".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg", ".ogg": "audio/ogg",
	".wav": "audio/wav", ".m4a": "audio/mp4", ".pdf": "application/pdf",
}
