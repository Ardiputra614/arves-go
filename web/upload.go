package web

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/validate"
)

// UploadRules limits what a file upload may be.
type UploadRules struct {
	MaxSize int64    // bytes; default 2 MB
	Types   []string // allowed types found by reading the file, e.g. "image/jpeg", "image/png", "application/pdf"
}

var extFor = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp",
	"application/pdf": ".pdf", "text/plain; charset=utf-8": ".txt", "application/zip": ".zip",
}

// SaveUpload stores the uploaded file of a form field in dir and returns the
// new file name. It checks the real file type from its first bytes (not the
// name or the browser's claim), limits the size, and picks a random name, so
// an upload cannot overwrite files or run as a script. Keep dir outside public/.
func (c *Context) SaveUpload(field, dir string, rules UploadRules) (string, error) {
	if rules.MaxSize <= 0 {
		rules.MaxSize = 2 << 20
	}
	fail := func(msg string) error {
		e := validate.Errors{}
		e.Add(field, msg)
		return e
	}
	f, h, err := c.Request.FormFile(field)
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return "", fail("is required")
		}
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return "", fail("is too large") // the whole request passed BodyLimit
		}
		return "", fail("could not be read")
	}
	defer f.Close()
	if h.Size > rules.MaxSize {
		return "", fail("is too large")
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	if n == 0 {
		return "", fail("is empty")
	}
	kind := http.DetectContentType(head[:n])
	ok := len(rules.Types) == 0
	for _, t := range rules.Types {
		if strings.HasPrefix(kind, t) {
			ok = true
		}
	}
	// HTML, SVG and XML can carry scripts that run when the file is opened
	// from this site, so they are refused even when Types is empty.
	if !ok || strings.Contains(kind, "html") || strings.Contains(kind, "svg") || strings.Contains(kind, "xml") {
		return "", fail("has a file type that is not allowed")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	ext := extFor[kind]
	if ext == "" {
		ext = ".bin"
	}
	name := secure.RandomToken(16) + ext
	out, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return "", err
	}
	// Count what is really written: the size in the form header is not
	// trusted on its own.
	written, err := io.Copy(out, io.LimitReader(f, rules.MaxSize+1))
	if err == nil && written > rules.MaxSize {
		err = fail("is too large")
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return name, nil
}
