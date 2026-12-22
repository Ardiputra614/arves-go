package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func page(w http.ResponseWriter, r *http.Request) { w.Write([]byte("page")) }

func TestTrimSlashStaysOnTheSite(t *testing.T) {
	h := TrimSlash("/files/")(http.HandlerFunc(page))
	for path, want := range map[string]string{
		"/blog/": "/blog", "/blog/?a=1": "/blog?a=1", "/a%20b/": "/a%20b", "/": "", "/blog": "", "/files/x/": "",
		"//evil.test/": "", "/%5Cevil.test/": "", "/\\evil.test/": "", "/%09/evil.test/": "", "/%2Fevil.test/": "",
	} {
		r := httptest.NewRequest("GET", "http://toko.test/", nil)
		p, q, _ := strings.Cut(path, "?")
		u, err := r.URL.Parse("http://toko.test" + strings.ReplaceAll(p, "\\", "%5C"))
		if err != nil {
			t.Fatal(err)
		}
		u.RawQuery = q
		r.URL = u
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("%s: went to %q, want %q", path, got, want)
		}
	}
}

func TestOneHost(t *testing.T) {
	h := OneHost("https://toko.test")(http.HandlerFunc(page))
	for in, want := range map[string]string{
		"http://www.toko.test/a?b=1":        "https://toko.test/a?b=1",
		"http://toko.test/a":                "",
		"http://www.toko.test//evil.test/x": "https://toko.test/evil.test/x",
		"http://lain.test/":                 "",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", in, nil))
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("%s: went to %q, want %q", in, got, want)
		}
	}
}

func TestCompress(t *testing.T) {
	long := strings.Repeat("halo dunia ", 500)
	get := func(h http.HandlerFunc, accept string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", accept)
		w := httptest.NewRecorder()
		Compress(h).ServeHTTP(w, r)
		return w
	}
	html := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Length", "5500")
		w.Header().Set("ETag", `"x"`)
		w.WriteHeader(201)
		io.WriteString(w, long[:10])
		io.WriteString(w, long[10:])
	}
	w := get(html, "br, gzip;q=0.8")
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(z)
	if err != nil || string(b) != long || w.Code != 201 || w.Header().Get("Content-Length") != "" || w.Header().Get("ETag") != `W/"x"` {
		t.Fatal("gzip:", err, w.Code, w.Header())
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"not asked for": get(html, "gzip;q=0"),
		"picture": get(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			io.WriteString(w, long)
		}, "gzip"),
		"small": get(page, "gzip"),
		"empty": get(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }, "gzip"),
	} {
		if w.Header().Get("Content-Encoding") != "" || w.Header().Get("Vary") != "Accept-Encoding" {
			t.Error(name, w.Header())
		}
	}
	if w := get(page, "gzip"); w.Body.String() != "page" {
		t.Error("small answer lost:", w.Body)
	}
	// flushed parts reach the browser before the handler is done
	w = get(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "part")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
	}, "gzip")
	if !w.Flushed {
		t.Error("flush did not pass through")
	}
}

func TestAllowCSP(t *testing.T) {
	h := SecureHeaders(false, "")(AllowCSP("img-src https:", "frame-src https://yt.test", "object-src 'self'", "bad")(http.HandlerFunc(page)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	want := "default-src 'self'; img-src 'self' data: https:; object-src 'self'; base-uri 'self'; frame-ancestors 'self'; form-action 'self'; frame-src 'self' https://yt.test"
	if got := w.Header().Get("Content-Security-Policy"); got != want {
		t.Fatalf("\n got %s\nwant %s", got, want)
	}
}
