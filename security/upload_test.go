package security_test

import (
	"bytes"
	"errors"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"testing"

	"github.com/Ardiputra614/arves-go/validate"
	"github.com/Ardiputra614/arves-go/web"
)

// disk is a storage disk that remembers what was written and deleted.
type disk struct {
	files     map[string]int
	read      int64 // read only this much (0: all)
	putErr    error
	deletions int
}

func (d *disk) Put(name string, r io.Reader) error {
	if d.read > 0 {
		r = io.LimitReader(r, d.read) // a disk that stops early
	}
	b, err := io.ReadAll(r)
	d.files[name] = len(b)
	if err != nil {
		return err
	}
	return d.putErr
}

func (d *disk) Delete(name string) error { delete(d.files, name); d.deletions++; return nil }

func store(t *testing.T, content []byte, max int64, d *disk) (string, error) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	f, _ := mw.CreateFormFile("file", "a.txt")
	f.Write(content)
	mw.Close()
	r := httptest.NewRequest("POST", "/", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	c := web.NewContext(nil, httptest.NewRecorder(), r)
	d.files = map[string]int{}
	return c.StoreUpload("file", d, "docs", web.UploadRules{MaxSize: max})
}

func TestStoreUploadNeverKeepsAShortFile(t *testing.T) {
	d := &disk{}
	exact := bytes.Repeat([]byte("a"), 1000)
	name, err := store(t, exact, 1000, d)
	if err != nil || d.files[name] != 1000 {
		t.Fatalf("exactly the limit: %v %v", err, d.files)
	}
	var invalid validate.Errors
	if _, err := store(t, append(exact, 'b'), 1000, d); !errors.As(err, &invalid) || len(d.files) != 0 {
		t.Fatalf("one byte over: %v %v", err, d.files)
	}
	d.read = 100
	if _, err := store(t, exact, 1000, d); err == nil || len(d.files) != 0 {
		t.Fatalf("a short write must fail and be removed: %v %v", err, d.files)
	}
	d.read, d.putErr = 0, errors.New("disk full")
	if _, err := store(t, exact, 1000, d); err == nil || len(d.files) != 0 {
		t.Fatalf("a failed write must be removed: %v %v", err, d.files)
	}
	d.putErr = nil
	for _, bad := range [][]byte{nil, {0x7f, 'E', 'L', 'F', 2, 1, 1, 0}, []byte("<html><script>")} {
		if _, err := store(t, bad, 1000, d); err == nil {
			t.Errorf("%q must be refused by the default types", bad)
		}
	}
}
