package storage

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLocalStaysInsideItsFolder(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "files")
	outside := filepath.Join(base, "secret")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "key.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	// a symlink inside the disk that points outside it
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("symlinks not available:", err)
	}
	d := Local{Root: root}
	if _, err := d.Open("link/key.txt"); err == nil {
		t.Error("read a file outside the disk through a symlink")
	}
	if err := d.Put("link/new.txt", strings.NewReader("x")); err == nil {
		t.Error("wrote a file outside the disk through a symlink")
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); err == nil {
		t.Error("file appeared outside the disk")
	}
	if err := d.Delete("link/key.txt"); err == nil {
		if _, err := os.Stat(filepath.Join(outside, "key.txt")); err != nil {
			t.Error("deleted a file outside the disk through a symlink")
		}
	}
	if d.Exists("link/key.txt") {
		t.Error("Exists saw a file outside the disk")
	}
	for _, bad := range []string{"../x", "a/../../x", "..\\x", "", "/", ".", "a\x00b"} {
		if err := d.Put(bad, strings.NewReader("x")); !errors.Is(err, ErrBadName) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestLocalPutLeavesNoTempFiles(t *testing.T) {
	root := t.TempDir()
	d := Local{Root: root, BaseURL: "/files/"}
	if err := d.Put("a/b c?.txt", strings.NewReader("isi")); err != nil {
		t.Fatal(err)
	}
	if got := d.URL("a/b c?.txt"); got != "/files/a/b%20c%3F.txt" {
		t.Errorf("URL: %s", got)
	}
	if err := d.Put("a/fail.txt", failingReader{}); err == nil {
		t.Fatal("a failed copy reported success")
	}
	if d.Exists("a/fail.txt") {
		t.Error("a failed copy left the target file")
	}
	entries, _ := os.ReadDir(filepath.Join(root, "a"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".upload-") {
			t.Error("temporary file left:", e.Name())
		}
	}
	st, err := os.Stat(filepath.Join(root, "a", "b c?.txt"))
	if err != nil || st.Mode().Perm() != 0o640 {
		t.Errorf("file mode: %v %v", st, err)
	}
}

func TestLocalConcurrentPutsGiveWholeFiles(t *testing.T) {
	d := Local{Root: t.TempDir()}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body := strings.Repeat(string(rune('a'+i)), 64*1024)
			if err := d.Put("same.txt", strings.NewReader(body)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	f, err := d.Open("same.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	if len(b) != 64*1024 || strings.Count(string(b), string(b[0])) != len(b) {
		t.Fatal("file mixes two writes")
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("disk gone") }
