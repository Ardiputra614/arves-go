package web

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/validate"
)

// UploadRules limits what a file upload may be.
type UploadRules struct {
	MaxSize int64 // bytes; default 2 MB
	// Types are the allowed types, found by reading the file, for example
	// "image/jpeg" or "image/" for any picture. Empty allows JPEG, PNG, GIF,
	// WebP, PDF, plain text and ZIP (which includes DOCX and XLSX).
	Types []string
}

var extFor = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp",
	"application/pdf": ".pdf", "text/plain; charset=utf-8": ".txt", "application/zip": ".zip",
}

// openUpload checks the file of a form field and picks a new random name for
// it. The returned reader is the file, and fails when what it gives is not the
// size of the upload or goes over rules.MaxSize. The caller closes the file.
func (c *Context) openUpload(field string, rules UploadRules) (multipart.File, *exactReader, string, error) {
	fail := func(msg string) error { return uploadError(field, msg) }
	f, h, err := c.Request.FormFile(field)
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return nil, nil, "", fail("is required")
		}
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, nil, "", fail("is too large") // the whole request passed BodyLimit
		}
		return nil, nil, "", fail("could not be read")
	}
	name, err := checkFile(f, h.Size, rules, fail)
	if err != nil {
		f.Close()
		return nil, nil, "", err
	}
	return f, &exactReader{r: f, size: h.Size, max: rules.MaxSize}, name, nil
}

var (
	errUploadTooLarge = errors.New("web: the upload is larger than allowed")
	errUploadShort    = errors.New("web: the upload ended before its size")
)

// exactReader counts what is really read, so a file over the limit or cut off
// makes the write fail instead of being stored short.
type exactReader struct {
	r            io.Reader
	n, size, max int64
}

func (e *exactReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	e.n += int64(n)
	if e.n > e.max {
		return 0, errUploadTooLarge
	}
	if err == io.EOF && e.n != e.size {
		return n, errUploadShort
	}
	return n, err
}

// result turns the outcome of a write into the error for the form. The write
// is only good when the whole file, and no more, was read.
func (e *exactReader) result(field string, err error) error {
	switch {
	case errors.Is(err, errUploadTooLarge) || e.n > e.max:
		return uploadError(field, "is too large")
	case errors.Is(err, errUploadShort):
		return uploadError(field, "could not be read")
	case err == nil && e.n != e.size:
		return uploadError(field, "could not be read")
	}
	return err
}

func uploadError(field, msg string) error {
	e := validate.Errors{}
	e.Add(field, msg)
	return e
}

func checkFile(f multipart.File, size int64, rules UploadRules, fail func(string) error) (string, error) {
	if size > rules.MaxSize {
		return "", fail("is too large")
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	if n == 0 {
		return "", fail("is empty")
	}
	kind := http.DetectContentType(head[:n])
	_, ok := extFor[kind]
	if len(rules.Types) > 0 {
		ok = false
		for _, t := range rules.Types {
			if t != "" && strings.HasPrefix(kind, t) {
				ok = true
			}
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
	ext := extFor[kind]
	if ext == "" {
		ext = ".bin"
	}
	return secure.RandomToken(16) + ext, nil
}

// SaveUpload stores the uploaded file of a form field in dir and returns the
// new file name. It checks the real file type from its first bytes (not the
// name or the browser's claim), limits the size, and picks a random name, so
// an upload cannot overwrite files or run as a script. Keep dir outside public/.
func (c *Context) SaveUpload(field, dir string, rules UploadRules) (string, error) {
	if rules.MaxSize <= 0 {
		rules.MaxSize = 2 << 20
	}
	f, data, name, err := c.openUpload(field, rules)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	out, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, data)
	err = data.result(field, err)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return name, nil
}

// StoreUpload is SaveUpload for a storage disk (a local folder or S3): the
// same checks, and it returns the stored name, such as "products/Ab3x.jpg".
// A failed upload is removed from the disk again.
//
//	name, err := c.StoreUpload("photo", disk, "products",
//	    web.UploadRules{Types: []string{"image/jpeg", "image/png"}})
func (c *Context) StoreUpload(field string, disk interface {
	Put(name string, r io.Reader) error
}, dir string, rules UploadRules) (string, error) {
	if rules.MaxSize <= 0 {
		rules.MaxSize = 2 << 20
	}
	f, data, name, err := c.openUpload(field, rules)
	if err != nil {
		return "", err
	}
	defer f.Close()
	name = path.Join(dir, name)
	err = disk.Put(name, data)
	if err = data.result(field, err); err != nil {
		if d, ok := disk.(interface{ Delete(name string) error }); ok {
			_ = d.Delete(name) // the name is new and random: nobody else's file
		}
		return "", err
	}
	return name, nil
}
