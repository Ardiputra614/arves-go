package web

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestExactReader(t *testing.T) {
	read := func(src io.Reader, size, max int64) error {
		e := &exactReader{r: src, size: size, max: max}
		_, err := io.Copy(io.Discard, e)
		return e.result("f", err)
	}
	if err := read(strings.NewReader("12345"), 5, 5); err != nil {
		t.Fatal(err)
	}
	if err := read(strings.NewReader("123456"), 5, 5); err == nil {
		t.Fatal("over the limit, whatever the header said")
	}
	if err := read(strings.NewReader("123"), 5, 10); err == nil {
		t.Fatal("cut off")
	}
	broken := errors.New("broken")
	if err := read(iotest.ErrReader(broken), 5, 10); !errors.Is(err, broken) {
		t.Fatalf("a reader error must come out: %v", err)
	}
}
