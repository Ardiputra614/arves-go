package errs

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestFormatThreeLines(t *testing.T) {
	SetLang("en")
	e := New("ARV-ROUTE-001", "home", "routes/web.go:3").At("routes/web.go", 9)
	lines := strings.Split(e.Error(), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d: %q", len(lines), e.Error())
	}
	if !strings.HasPrefix(lines[0], "ARV-ROUTE-001  routes/web.go:9  route name \"home\" is used twice") {
		t.Errorf("line 1 = %q", lines[0])
	}
	if !strings.Contains(lines[1], "routes/web.go:3") {
		t.Errorf("cause should name first place: %q", lines[1])
	}
}

func TestIndonesian(t *testing.T) {
	SetLang("id")
	defer SetLang("en")
	if got := New("ARV-ROUTE-002", "x").Error(); !strings.Contains(got, "Penyebab:") || !strings.Contains(got, "Perbaiki:") {
		t.Errorf("want Indonesian labels, got %q", got)
	}
}

func TestClip(t *testing.T) {
	long := strings.Repeat("a", 300)
	for _, l := range strings.Split(New("ARV-VIEW-002", long).Error(), "\n") {
		if n := utf8.RuneCountInString(l); n > MaxLine {
			t.Errorf("line has %d runes: %q", n, l)
		}
	}
}

func TestStatus(t *testing.T) {
	if New("ARV-ROUTE-404", "GET", "/").HTTPStatus() != 404 {
		t.Error("404 code should give status 404")
	}
	if New("ARV-CFG-001", "APP_KEY").HTTPStatus() != 500 {
		t.Error("codes without status should give 500")
	}
}
