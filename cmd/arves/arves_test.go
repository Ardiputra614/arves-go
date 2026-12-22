package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNames(t *testing.T) {
	cases := map[string][3]string{
		"Product":      {"Product", "product", "products"},
		"OrderItem":    {"OrderItem", "order_item", "order_items"},
		"category":     {"Category", "category", "categories"},
		"box":          {"Box", "box", "boxes"},
		"user-profile": {"UserProfile", "user_profile", "user_profiles"},
	}
	for in, want := range cases {
		p, s := pascal(snakeCase(in)), snakeCase(in)
		if p != want[0] || s != want[1] || pluralize(s) != want[2] {
			t.Errorf("%s: got %s %s %s", in, p, s, pluralize(s))
		}
	}
}

func TestEveryStubRenders(t *testing.T) {
	dir := t.TempDir()
	data := map[string]any{
		"Name": "Product", "Title": "Toko", "Module": "toko", "Replace": "", "API": false,
		"DB": "sqlite", "DSN": "file:x.db", "DBImport": "modernc.org/sqlite", "Key": "k", "Lang": "en",
		"Snake": "product", "Plural": "products", "PluralName": "Products", "Table": "products", "Stamp": "2026_01_01_000000",
	}
	n := 0
	fs.WalkDir(stubs, "stubs", func(p string, d fs.DirEntry, err error) error {
		if d.IsDir() {
			return nil
		}
		out := filepath.Join(dir, strings.ReplaceAll(p, "/", "_"))
		if err := writeStub(out, strings.TrimPrefix(p, "stubs/"), data); err != nil {
			t.Errorf("%s: %v", p, err)
		}
		n++
		return nil
	})
	if n < 15 {
		t.Errorf("only %d stubs found", n)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "stubs_make_model.go.tmpl"))
	if !strings.Contains(string(b), "*database.Query[Product]") {
		t.Errorf("model stub:\n%s", b)
	}
}

func TestNewRefusesBadInput(t *testing.T) {
	if err := newProject([]string{"1bad"}); err == nil {
		t.Error("bad name should fail")
	}
	if err := newProject([]string{"x", "--db", "oracle"}); err == nil {
		t.Error("unknown database should fail")
	}
}

// A new project carries its own name everywhere it is shown, like
// `laravel new`; the framework is only a dependency.
func TestNewProjectUsesItsOwnName(t *testing.T) {
	root, _ := filepath.Abs("../..")
	t.Chdir(t.TempDir())
	if err := newProject([]string{"toko-baju", "--module", "github.com/kamu/toko-baju", "--framework", root, "--no-tailwind", "--db", "postgres"}); err != nil {
		t.Fatal(err)
	}
	read := func(f string) string {
		b, err := os.ReadFile(filepath.Join("toko-baju", f))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if !strings.HasPrefix(read("go.mod"), "module github.com/kamu/toko-baju\n") {
		t.Errorf("go.mod:\n%s", read("go.mod"))
	}
	if !strings.Contains(read("main.go"), `"github.com/kamu/toko-baju/routes"`) {
		t.Errorf("main.go does not import the project's own packages:\n%s", read("main.go"))
	}
	env := read(".env")
	if !strings.Contains(env, `APP_NAME="Toko Baju"`) || !strings.Contains(env, "/toko_baju?") {
		t.Errorf(".env:\n%s", env)
	}
	if !strings.HasPrefix(read("README.md"), "# Toko Baju") {
		t.Errorf("README:\n%s", read("README.md"))
	}
	if strings.Contains(read("resources/views/home.html"), "ARVES GO") {
		t.Errorf("welcome page shows the framework name:\n%s", read("resources/views/home.html"))
	}
	for _, bad := range []string{"/abs", "a//b", "a/../b", "spasi di", "trailing/"} {
		if err := newProject([]string{"x" + strings.ReplaceAll(bad, "/", "")[:1], "--module", bad}); err == nil {
			t.Errorf("module %q accepted", bad)
		}
	}
}
