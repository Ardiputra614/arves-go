package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestSite(t *testing.T) {
	dir := t.TempDir()
	files, err := buildSite(filepath.Join("..", ".."), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 10 {
		t.Fatalf("only %d files", len(files))
	}
	href := regexp.MustCompile(`href="([^"]+)"`)
	for _, f := range files {
		if !strings.HasSuffix(f, ".html") {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(dir, f))
		s := string(b)
		if strings.Contains(s, "\x00") || strings.Contains(s, "<script") {
			t.Errorf("%s has leftover markers or a script", f)
		}
		for _, m := range href.FindAllStringSubmatch(s, -1) {
			h := m[1]
			if strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "#") {
				continue
			}
			name, _, _ := strings.Cut(h, "#")
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				t.Errorf("%s links to missing %s", f, h)
			}
		}
	}
	idx, _ := os.ReadFile(filepath.Join(dir, "index.html"))
	if !strings.Contains(string(idx), `href="uji-layanan.html"`) {
		t.Error("index must list the testing guide")
	}
}

func TestRender(t *testing.T) {
	link := func(s string) string { return s }
	got := render("# Judul\n\nTeks **tebal** dan `a<b` serta [situs](https://x.test) dan [jahat](javascript:alert(1)).\n\n- satu\n- dua\n\n| A | B |\n|---|---|\n| `x\\|y` | 2 |\n\n```go\nif a < b {}\n```\n", link)
	for _, want := range []string{
		`<h1 id="judul">Judul</h1>`, "<strong>tebal</strong>", "<code>a&lt;b</code>", `<a href="https://x.test">situs</a>`,
		"<li>satu</li>", "<td><code>x|y</code></td>", "if a &lt; b {}",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "javascript:") && strings.Contains(got, `href="javascript`) {
		t.Error("javascript: links must not become links")
	}
}
