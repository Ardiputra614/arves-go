package middleware

import (
	"bufio"
	"compress/gzip"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// TrimSlash sends /page/ to /page, so search engines see one address per
// page. It never leaves the site: a path such as "/\evil.com/", which some
// browsers read as another site, is left alone. Paths that start with one of
// skip keep their slash. Add it with app.Wrap.
func TrimSlash(skip ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Path
			if (r.Method != http.MethodGet && r.Method != http.MethodHead) || len(p) < 2 || !strings.HasSuffix(p, "/") ||
				slices.ContainsFunc(skip, func(s string) bool { return strings.HasPrefix(p, s) }) {
				next.ServeHTTP(w, r)
				return
			}
			to := strings.TrimRight(r.URL.EscapedPath(), "/")
			if !plainPath(p) || to == "" {
				next.ServeHTTP(w, r)
				return
			}
			if r.URL.RawQuery != "" {
				to += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, to, http.StatusPermanentRedirect)
		})
	}
}

// plainPath refuses paths a browser could read as another site: "//host",
// "/\host" and paths with control characters, which browsers drop.
func plainPath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsRune(p, '\\') {
		return false
	}
	return !strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// OneHost sends visitors of the other hosts to the same page on siteURL (your
// APP_URL) with a 301. Without other hosts it covers www: www.example.com
// goes to example.com, or the other way round. Add it with app.Wrap.
func OneHost(siteURL string, others ...string) func(http.Handler) http.Handler {
	u, err := url.Parse(siteURL)
	if err != nil || u.Host == "" {
		return func(next http.Handler) http.Handler { return next }
	}
	if len(others) == 0 {
		if bare, ok := strings.CutPrefix(u.Host, "www."); ok {
			others = []string{bare}
		} else {
			others = []string{"www." + u.Host}
		}
	}
	base := u.Scheme + "://" + u.Host
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if slices.ContainsFunc(others, func(h string) bool { return strings.EqualFold(h, r.Host) }) {
				to := base + "/" + strings.TrimLeft(r.URL.EscapedPath(), "/")
				if r.URL.RawQuery != "" {
					to += "?" + r.URL.RawQuery
				}
				http.Redirect(w, r, to, http.StatusMovedPermanently)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ---- gzip ----

const minCompress = 1024

var gzips = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return w
}}

// Compress sends text answers of 1 KB and more (HTML, CSS, JS, JSON, XML,
// SVG) with gzip. Pictures, event streams, range requests and answers that
// are already compressed pass unchanged. Leave it out when a proxy in front
// compresses. Add it with app.Wrap.
func Compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Accept-Encoding")
		if r.Method == http.MethodHead || r.Header.Get("Range") != "" || r.Header.Get("Upgrade") != "" ||
			strings.Contains(r.Header.Get("Accept"), "text/event-stream") ||
			!acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		g := &gzipWriter{ResponseWriter: w}
		next.ServeHTTP(g, r)
		g.close() // not deferred: after a panic the answer must not look complete
	})
}

func acceptsGzip(h string) bool {
	for _, part := range strings.Split(h, ",") {
		name, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") {
			q = strings.ReplaceAll(q, " ", "")
			return q != "q=0" && q != "q=0.0" && q != "q=0.00" && q != "q=0.000"
		}
	}
	return false
}

func isText(ct string) bool {
	ct = strings.ToLower(ct)
	if strings.HasPrefix(ct, "text/event-stream") {
		return false
	}
	for _, t := range []string{"text/", "application/json", "application/javascript", "application/xml", "application/rss+xml", "application/ld+json", "application/manifest+json", "image/svg+xml"} {
		if strings.HasPrefix(ct, t) {
			return true
		}
	}
	return false
}

// gzipWriter waits for the first 1 KB before it decides, so small answers
// stay plain.
type gzipWriter struct {
	http.ResponseWriter
	gz      *gzip.Writer
	buf     []byte
	status  int
	decided bool
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.decided {
		return
	}
	if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
		g.ResponseWriter.WriteHeader(code) // early hints: the real answer follows
		return
	}
	if g.status == 0 {
		g.status = code
	}
	if code == http.StatusSwitchingProtocols || code == http.StatusNoContent || code == http.StatusNotModified {
		g.decide(false)
	}
}

func (g *gzipWriter) decide(compress bool) {
	if g.decided {
		return
	}
	g.decided = true
	h := g.ResponseWriter.Header()
	if compress && h.Get("Content-Encoding") == "" && h.Get("Content-Range") == "" {
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		if tag := h.Get("ETag"); tag != "" && !strings.HasPrefix(tag, "W/") {
			h.Set("ETag", "W/"+tag) // not byte for byte the same any more
		}
		g.gz = gzips.Get().(*gzip.Writer)
		g.gz.Reset(g.ResponseWriter)
	}
	if g.status == 0 {
		g.status = http.StatusOK
	}
	g.ResponseWriter.WriteHeader(g.status)
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if !g.decided {
		ct := g.Header().Get("Content-Type")
		if ct != "" && !isText(ct) {
			g.decide(false)
			return g.out(p)
		}
		g.buf = append(g.buf, p...)
		if len(g.buf) < minCompress {
			return len(p), nil
		}
		if err := g.release(true); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	return g.out(p)
}

// release decides and sends what was held back.
func (g *gzipWriter) release(compress bool) error {
	if g.Header().Get("Content-Type") == "" && len(g.buf) > 0 {
		g.Header().Set("Content-Type", http.DetectContentType(g.buf))
	}
	g.decide(compress && isText(g.Header().Get("Content-Type")))
	buf := g.buf
	g.buf = nil
	if len(buf) == 0 {
		return nil
	}
	_, err := g.out(buf)
	return err
}

func (g *gzipWriter) out(p []byte) (int, error) {
	if g.gz != nil {
		return g.gz.Write(p)
	}
	return g.ResponseWriter.Write(p)
}

func (g *gzipWriter) close() {
	if !g.decided && (g.status != 0 || len(g.buf) > 0) {
		_ = g.release(false)
	}
	if g.gz != nil {
		_ = g.gz.Close()
		gzips.Put(g.gz)
		g.gz = nil
	}
}

// Flush sends what is ready, for pages that are written in parts.
func (g *gzipWriter) Flush() {
	if !g.decided {
		_ = g.release(true)
	}
	if g.gz != nil {
		_ = g.gz.Flush()
	}
	_ = http.NewResponseController(g.ResponseWriter).Flush()
}

func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzipWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	g.decided = true // the connection is no longer ours to answer
	return http.NewResponseController(g.ResponseWriter).Hijack()
}
