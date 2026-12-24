package storage

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPublicServesUploadsSafely(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "up")
	for name, body := range map[string]string{"a.png": "png", "x.html": "<script>", "x.svg": "<svg>", ".env": "secret", "sub/b.jpg": "jpg", "../luar.txt": "outside"} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := Local{Root: root}.Public()
	for path, want := range map[string]int{"/a.png": 200, "/sub/b.jpg": 200, "/x.html": 200, "/x.svg": 200, "/.env": 404, "/sub": 404, "/sub/": 404, "/": 404, "/../luar.txt": 404, "/hilang.png": 404} {
		r := httptest.NewRequest("GET", "http://t.test/", nil)
		r.URL.Path = path
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
		download := w.Header().Get("Content-Disposition") != "" && w.Header().Get("Content-Type") == "application/octet-stream"
		if (path == "/x.html" || path == "/x.svg") != download {
			t.Errorf("%s: %v", path, w.Header())
		}
	}
}
