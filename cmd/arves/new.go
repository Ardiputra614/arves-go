package main

import (
	"crypto/rand"
	"embed"
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
	"unicode"

	"github.com/Ardiputra614/arves-go/errs"
)

//go:embed stubs
var stubs embed.FS

var nameRule = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// moduleRule accepts Go module paths such as "toko" or "github.com/you/toko".
var moduleRule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~-]*(/[A-Za-z0-9._~-]+)*$`)

type project struct {
	Name, Title, Module, Replace string
	API                          bool
	DB, DSN, DBImport, Key, Lang string
	Docs                         []string // docs/ files listed in AGENTS.md
	Tailwind                     bool
}

var dbDefaults = map[string][2]string{
	"sqlite":    {"file:data/app.db?_pragma=foreign_keys(1)", "modernc.org/sqlite"},
	"postgres":  {"postgres://postgres:postgres@localhost:5432/%s?sslmode=disable", "github.com/jackc/pgx/v5/stdlib"},
	"mysql":     {"root:@tcp(localhost:3306)/%s?parseTime=true", "github.com/go-sql-driver/mysql"},
	"mariadb":   {"root:@tcp(localhost:3306)/%s?parseTime=true", "github.com/go-sql-driver/mysql"},
	"sqlserver": {"sqlserver://sa:password@localhost:1433?database=%s", "github.com/microsoft/go-mssqldb"},
}

// newProject makes a ready-to-run project folder.
func newProject(args []string) error {
	p := project{Lang: "en", Tailwind: true}
	var name, module string
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch {
		case a == "--api":
			p.API = true
		case a == "--no-tailwind":
			p.Tailwind = false
		case a == "--db":
			p.DB = next()
		case strings.HasPrefix(a, "--db="):
			p.DB = strings.TrimPrefix(a, "--db=")
		case a == "--lang":
			p.Lang = next()
		case a == "--framework":
			p.Replace = next()
		case a == "--module":
			module = next()
		case strings.HasPrefix(a, "--module="):
			module = strings.TrimPrefix(a, "--module=")
		case strings.HasPrefix(a, "-"):
			return errs.New("ARV-CLI-001", a)
		default:
			name = a
		}
	}
	if !nameRule.MatchString(name) {
		return errs.New("ARV-CLI-003", name)
	}
	if module == "" {
		module = strings.ToLower(name)
	}
	if !moduleRule.MatchString(module) || strings.Contains(module, "..") {
		return errs.New("ARV-CLI-012", module)
	}
	if _, err := os.Stat(name); err == nil {
		return errs.New("ARV-CLI-002", name)
	}
	if p.Replace == "" {
		p.Replace = os.Getenv("ARVES_FRAMEWORK")
	}
	if p.Replace != "" {
		abs, err := filepath.Abs(p.Replace)
		if err != nil {
			return err
		}
		p.Replace = abs
	}
	p.Name, p.Module = name, module
	p.Title = titleCase(name)
	if p.DB != "" {
		d, ok := dbDefaults[p.DB]
		if !ok {
			return errs.New("ARV-DB-001", p.DB)
		}
		p.DSN = d[0]
		if strings.Contains(d[0], "%s") {
			p.DSN = fmt.Sprintf(d[0], strings.ReplaceAll(strings.ToLower(name), "-", "_"))
		}
		p.DBImport = d[1]
	}
	p.Key = newKey()

	files := map[string]string{
		"go.mod":                     "common/go.mod.tmpl",
		".gitignore":                 "common/gitignore.tmpl",
		".env":                       "common/env.tmpl",
		".env.example":               "common/env.tmpl",
		"AGENTS.md":                  "common/AGENTS.md.tmpl",
		"README.md":                  "common/README.md.tmpl",
		"app/models/models.go":       "common/models.go.tmpl",
		"database/migrations/doc.go": "common/migrations.go.tmpl",
		"database/seeders/doc.go":    "common/seeders.go.tmpl",
		"CLAUDE.md":                  "common/CLAUDE.md.tmpl",
		"app/providers/providers.go": "common/providers.go.tmpl",
		"docs/ai/README.md":          "common/ai-readme.md.tmpl",
		"Dockerfile":                 "deploy/Dockerfile.tmpl",
		".dockerignore":              "deploy/dockerignore.tmpl",
		".github/workflows/ci.yml":   "deploy/ci.yml.tmpl",
	}
	if p.API {
		files["main.go"] = "api/main.go.tmpl"
		files["routes/api.go"] = "api/routes.go.tmpl"
		files["app/controllers/ping.go"] = "api/ping.go.tmpl"
	} else {
		files["main.go"] = "web/main.go.tmpl"
		files["routes/web.go"] = "web/routes.go.tmpl"
		files["app/controllers/home.go"] = "web/home.go.tmpl"
		files["resources/views/layouts/app.html"] = "web/layout.html.tmpl"
		files["resources/views/home.html"] = "web/page.html.tmpl"
		files["resources/views/components/card.html"] = "web/card.html.tmpl"
		files["public/app.css"] = "web/app.css.tmpl" // works before Tailwind first runs
		files["public/js/arves.js"] = "web/arves.js.tmpl"
		if p.Tailwind {
			files["resources/css/app.css"] = "web/tailwind.css.tmpl"
		}
	}
	for out, stub := range files {
		data := any(p)
		if out == ".env.example" {
			q := p
			q.Key = ""
			data = q
		}
		if err := writeStub(filepath.Join(name, out), stub, data); err != nil {
			return err
		}
	}
	if p.DB == "sqlite" {
		os.MkdirAll(filepath.Join(name, "data"), 0o755)
	}

	fmt.Printf("Created %s\n", name)
	if err := tidy(name, p.DBImport, p.Replace == ""); err != nil {
		fmt.Println("Could not download dependencies yet:", err)
		fmt.Printf("Run this later:  cd %s && go mod tidy\n", name)
	}
	fmt.Printf("\nNext:\n  cd %s\n  arves serve\n", name)
	return nil
}

// frameworkRef is the version new projects get: ARVES_VERSION, or main.
func frameworkRef() string {
	if v := os.Getenv("ARVES_VERSION"); v != "" {
		return v
	}
	return "main"
}

func tidy(dir, driver string, fetchFramework bool) error {
	run := func(args ...string) error {
		c := exec.Command("go", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			return fmt.Errorf("go %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
		}
		return nil
	}
	if fetchFramework {
		if err := run("get", "github.com/Ardiputra614/arves-go@"+frameworkRef()); err != nil {
			return err
		}
	}
	if driver != "" {
		if err := run("get", driver); err != nil {
			return err
		}
	}
	return run("mod", "tidy")
}

func writeStub(path, stub string, data any) error {
	src, err := fs.ReadFile(stubs, "stubs/"+stub)
	if err != nil {
		return err
	}
	t, err := template.New(stub).Delims("[[", "]]").Parse(string(src))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return errs.New("ARV-CLI-005", path)
		}
		return err
	}
	defer f.Close()
	return t.Execute(f, data)
}

func newKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return "base64:" + base64.StdEncoding.EncodeToString(b)
}

func titleCase(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' })
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// keyGenerate writes a new APP_KEY into the .env file.
func keyGenerate(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(b), "\n")
	key, found := newKey(), false
	for i, l := range lines {
		if strings.HasPrefix(l, "APP_KEY=") {
			lines[i], found = "APP_KEY="+key, true
		}
	}
	if !found {
		lines = append([]string{"APP_KEY=" + key}, lines...)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		return err
	}
	fmt.Println("APP_KEY written to", path)
	return nil
}
