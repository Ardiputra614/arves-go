package web

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/validate"
)

func pngBytes(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// upload posts one file and runs SaveUpload on it.
func upload(t *testing.T, dir, filename string, content []byte, rules UploadRules) (string, error) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("photo", filename)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(content)
	mw.Close()
	r := httptest.NewRequest("POST", "/", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	c := NewContext(&Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, httptest.NewRecorder(), r)
	return c.SaveUpload("photo", dir, rules)
}

func fieldError(err error) string {
	var v validate.Errors
	if errors.As(err, &v) {
		return strings.Join(v["photo"], ",")
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestSaveUpload(t *testing.T) {
	dir := t.TempDir()
	images := UploadRules{Types: []string{"image/png", "image/jpeg"}, MaxSize: 1 << 20}

	name, err := upload(t, dir, "../../../etc/passwd.png", pngBytes(t), images)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(name, "/") || strings.Contains(name, "..") || !strings.HasSuffix(name, ".png") || len(name) < 20 {
		t.Fatalf("saved name %q must be random, without the sent name", name)
	}
	st, err := os.Stat(filepath.Join(dir, name))
	if err != nil || st.Mode().Perm()&0o007 != 0 {
		t.Fatalf("saved file must not be readable by others: %v %v", st.Mode(), err)
	}

	cases := []struct {
		what, file string
		content    []byte
		rules      UploadRules
		want       string
	}{
		{"empty file", "a.png", nil, images, "is empty"},
		{"too large", "a.png", append(pngBytes(t), make([]byte, 2<<20)...), images, "is too large"},
		{"HTML named .png", "a.png", []byte("<html><script>alert(1)</script></html>"), images, "not allowed"},
		{"HTML when any type is allowed", "a.txt", []byte("<!DOCTYPE html><script>x</script>"), UploadRules{}, "not allowed"},
		{"SVG when any type is allowed", "a.svg", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>x</script></svg>`), UploadRules{}, "not allowed"},
		{"damaged image", "a.png", []byte("\x89PNx rusak"), images, "not allowed"},
		{"PDF where only images are allowed", "a.png", []byte("%PDF-1.4\n%..."), images, "not allowed"},
	}
	for _, c := range cases {
		if _, err := upload(t, dir, c.file, c.content, c.rules); !strings.Contains(fieldError(err), c.want) {
			t.Errorf("%s: got %q, want %q", c.what, fieldError(err), c.want)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("refused uploads must leave no files, found %d", len(entries))
	}
}

func TestSaveUploadConcurrent(t *testing.T) {
	dir := t.TempDir()
	img := pngBytes(t)
	var wg sync.WaitGroup
	names := make(chan string, 30)
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name, err := upload(t, dir, "sama.png", img, UploadRules{Types: []string{"image/png"}})
			if err != nil {
				t.Error(err)
			}
			names <- name
		}()
	}
	wg.Wait()
	close(names)
	seen := map[string]bool{}
	for n := range names {
		if seen[n] {
			t.Fatalf("two uploads got the same name %s", n)
		}
		seen[n] = true
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 30 {
		t.Fatalf("want 30 files, got %d", len(entries))
	}
}

func TestUploadOverBodyLimitSaysTooLarge(t *testing.T) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("photo", "a.png")
	fw.Write(append(pngBytes(t), make([]byte, 64<<10)...))
	mw.Close()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10) // what middleware.BodyLimit does
	c := NewContext(&Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, w, r)
	if _, err := c.SaveUpload("photo", t.TempDir(), UploadRules{}); fieldError(err) != "is too large" {
		t.Fatalf("got %v", err)
	}
}

func TestBindMultipartOverBodyLimitIs413(t *testing.T) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("name", strings.Repeat("x", 16<<10))
	mw.Close()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	c := NewContext(&Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, w, r)
	var f struct {
		Name string `form:"name"`
	}
	var e *errs.Error
	if err := c.Bind(&f); !errors.As(err, &e) || e.Code != "ARV-HTTP-413" {
		t.Fatalf("got %v", err)
	}
}
