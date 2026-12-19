package errs

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzFormat makes sure any message stays within 3 lines of 100 runes.
func FuzzFormat(f *testing.F) {
	f.Add("ARV-VIEW-002", "unexpected } in operand")
	f.Add("ARV-ROUTE-001", "%s%d%[9]q\n\r")
	f.Fuzz(func(t *testing.T, code, arg string) {
		out := New(code, arg, arg).At("x.go", 1).Error()
		lines := strings.Split(out, "\n")
		if len(lines) > 3 {
			t.Fatalf("%d lines", len(lines))
		}
		for _, l := range lines {
			if utf8.RuneCountInString(l) > MaxLine {
				t.Fatalf("long line %q", l)
			}
		}
	})
}
