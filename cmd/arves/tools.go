package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/secure"
)

// ---- arves check ----

type finding struct {
	level, place, msg string
}

// check looks for mistakes and risky settings before going to production.
// It exits with an error when anything at level "error" is found.
func check(args []string) error {
	if _, err := projectModule(); err != nil {
		return err
	}
	for _, a := range args {
		if a == "--install-hook" {
			return installHook()
		}
	}
	var fs []finding
	add := func(level, place, msg string) { fs = append(fs, finding{level, place, msg}) }

	env := readEnv(".env")
	prodEnv := readEnv(".env.production")
	for k, v := range prodEnv {
		env[k] = v
	}
	if env["APP_ENV"] == "production" {
		if env["APP_DEBUG"] == "true" {
			add("error", ".env", "APP_DEBUG=true in production shows code details to visitors")
		}
		if env["MAIL_DRIVER"] == "" || env["MAIL_DRIVER"] == "log" {
			add("warn", ".env", "MAIL_DRIVER=log in production: emails are not sent")
		}
		for _, k := range []string{"DB_DSN", "DATABASE_URL"} {
			if v := env[k]; strings.Contains(v, "sslmode=disable") && !strings.Contains(v, "localhost") && !strings.Contains(v, "127.0.0.1") {
				add("warn", ".env", k+" turns off TLS to a remote database")
			}
		}
	}
	if k := env["APP_KEY"]; k == "" {
		add("warn", ".env", "APP_KEY is empty; run arves key:generate")
	} else if _, err := secure.ParseKey(k); err != nil {
		add("error", ".env", "APP_KEY is not valid; run arves key:generate")
	}
	if gitTracked(".env") {
		add("error", ".env", ".env is tracked by git; secrets would be published (git rm --cached .env)")
	}

	run := func(name string, cmd ...string) string {
		c := exec.Command(cmd[0], cmd[1:]...)
		out, err := c.CombinedOutput()
		if err != nil {
			return strings.TrimSpace(string(out))
		}
		_ = name
		return ""
	}
	if out := run("vet", "go", "vet", "./..."); out != "" {
		add("error", "go vet", firstLines(out, 3))
	}
	if out, _ := exec.Command("gofmt", "-l", ".").Output(); len(strings.TrimSpace(string(out))) > 0 {
		add("warn", "gofmt", "not formatted: "+strings.Join(strings.Fields(string(out)), ", "))
	}
	if path, err := exec.LookPath("govulncheck"); err == nil {
		if out := run("vuln", path, "./..."); out != "" {
			add("error", "govulncheck", firstLines(out, 3))
		}
	} else {
		add("info", "govulncheck", "not installed: go install golang.org/x/vuln/cmd/govulncheck@latest")
	}
	if path, err := exec.LookPath("gosec"); err == nil {
		if out := run("gosec", path, "-quiet", "./..."); out != "" {
			add("warn", "gosec", firstLines(out, 3))
		}
	}
	scanCode(add)

	sort.SliceStable(fs, func(i, j int) bool { return rank(fs[i].level) < rank(fs[j].level) })
	errorsFound := 0
	for _, f := range fs {
		if f.level == "error" {
			errorsFound++
		}
		fmt.Printf("%-5s  %s  %s\n", strings.ToUpper(f.level), f.place, f.msg)
	}
	if len(fs) == 0 {
		fmt.Println("arves check: nothing found")
	}
	if errorsFound > 0 {
		return errs.New("ARV-CHECK-001", errorsFound)
	}
	return nil
}

func rank(l string) int { return map[string]int{"error": 0, "warn": 1, "info": 2}[l] }

var risky = []struct {
	re  *regexp.Regexp
	msg string
}{
	{regexp.MustCompile(`WhereRaw\(.*(Sprintf\(|"\s*\+\s*[a-zA-Z])`), "WhereRaw built from strings can allow SQL injection; pass values as ? arguments"},
	{regexp.MustCompile(`\.(Exec|Query|QueryRow)(Context)?\(.*(Sprintf\(|"\s*\+\s*[a-zA-Z])`), "SQL built from strings can allow SQL injection; pass values as ? arguments"},
	{regexp.MustCompile(`auth\.IssueToken\(.*,\s*0\s*\)`), "this API token never expires; give it a lifetime, or set API_TOKEN_MAX_DAYS"},
	{regexp.MustCompile(`template\.HTML\(`), "template.HTML skips escaping; make sure the value never comes from users"},
	{regexp.MustCompile(`RedirectAway\(c\.(Query|Form|Param)`), "RedirectAway with user input is an open redirect; use c.Redirect"},
	{regexp.MustCompile(`InsecureSkipVerify:\s*true`), "TLS checking is turned off"},
	{regexp.MustCompile(`http\.Get\(`), "http.Get with a URL from users can reach internal services; use safehttp.Get"},
	{regexp.MustCompile(`(?i)(password|secret|api_?key)\s*[:=]\s*"[^"]{6,}"`), "a secret seems to be written in the code; move it to .env"},
}

func scanCode(add func(level, place, msg string)) {
	filepath.WalkDir(".", func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if n := d.Name(); p != "." && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if strings.Contains(line, "arves:ignore") || strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			for _, r := range risky {
				if r.re.MatchString(line) {
					add("warn", fmt.Sprintf("%s:%d", p, n), r.msg)
				}
			}
		}
		return nil
	})
}

func installHook() error {
	if _, err := os.Stat(".git"); err != nil {
		return fmt.Errorf("no .git folder here")
	}
	hook := filepath.Join(".git", "hooks", "pre-push")
	body := "#!/bin/sh\n# installed by arves check --install-hook\narves check || { echo 'arves check found problems; push stopped (git push --no-verify to skip)'; exit 1; }\n"
	if err := os.WriteFile(hook, []byte(body), 0o755); err != nil {
		return err
	}
	fmt.Println("pre-push hook installed:", hook)
	return nil
}

func readEnv(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		k, v, _ := strings.Cut(l, "=")
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return out
}

func gitTracked(path string) bool {
	err := exec.Command("git", "ls-files", "--error-unmatch", path).Run()
	return err == nil
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = append(lines[:n], fmt.Sprintf("(+%d more lines)", len(lines)-n))
	}
	return strings.Join(lines, " | ")
}

// ---- arves doctor ----

func doctor() error {
	ok := func(good bool, msg, fix string) {
		mark := "ok  "
		if !good {
			mark = "fix "
			msg += "  ->  " + fix
		}
		fmt.Println(mark, msg)
	}
	ver := runtime.Version()
	if out, err := exec.Command("go", "version").Output(); err == nil {
		ver = strings.TrimSpace(string(out))
	}
	ok(goAtLeast(ver, 26), ver, "install Go 1.26 or newer from https://go.dev/dl")
	_, err := projectModule()
	ok(err == nil, "ARVES GO project (go.mod)", "run arves inside your project, or arves new")
	env := readEnv(".env")
	_, envErr := os.Stat(".env")
	ok(envErr == nil, ".env file", "cp .env.example .env")
	ok(env["APP_KEY"] != "", "APP_KEY", "arves key:generate")
	_, err = exec.LookPath("govulncheck")
	ok(err == nil, "govulncheck (for arves check)", "go install golang.org/x/vuln/cmd/govulncheck@latest")
	if _, err := os.Stat("package.json"); err == nil {
		_, err := exec.LookPath("npm")
		ok(err == nil, "npm (frontend)", "install Node.js 20+")
	}
	return nil
}

func goAtLeast(v string, minor int) bool {
	m := regexp.MustCompile(`go1\.(\d+)`).FindStringSubmatch(v)
	if m == nil {
		return true
	}
	var n int
	fmt.Sscan(m[1], &n)
	return n >= minor
}

// ---- arves build ----

func build(args []string) error {
	if _, err := projectModule(); err != nil {
		return err
	}
	if _, err := os.Stat("package.json"); err == nil {
		if _, err := os.Stat("node_modules"); err != nil {
			return fmt.Errorf("arves: run npm install first (package.json found, node_modules missing)")
		}
		fmt.Println("arves: npm run build")
		c := exec.Command("npm", "run", "build")
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		if err := c.Run(); err != nil {
			return err
		}
	}
	if usesTailwind() {
		fmt.Println("arves: tailwindcss --minify ->", filepath.Join("public", "app.css"))
		if err := tailwindBuild(); err != nil {
			return err
		}
	}
	out := filepath.Join("bin", "app")
	if len(args) > 0 {
		out = args[0]
	}
	fmt.Println("arves: go build ->", out)
	c := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, ".")
	c.Env = append(os.Environ(), "CGO_ENABLED=0")
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return err
	}
	if st, err := os.Stat(out); err == nil {
		fmt.Printf("arves: done, %.1f MB\n", float64(st.Size())/1e6)
	}
	return nil
}

// ---- arves context ----

// writeContext writes docs/ai/context.md: a short map of the project for AI
// agents, so they read one small file instead of the whole code.
func writeContext() error {
	mod, err := projectModule()
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Project context: %s\n\nMade by `arves context` on %s. Run it again after big changes.\n\n", mod, time.Now().Format("2006-01-02"))

	b.WriteString("## Routes\n\n```\n")
	if out, err := exec.Command("go", "run", ".", "route:list").Output(); err == nil {
		b.Write(out)
	} else {
		b.WriteString("(could not run go run . route:list)\n")
	}
	b.WriteString("```\n\n## Models\n\n")
	for _, m := range models("app/models") {
		b.WriteString("- " + m + "\n")
	}
	b.WriteString("\n## Migrations\n\n")
	files, _ := filepath.Glob("database/migrations/*.go")
	for _, f := range files {
		if n := filepath.Base(f); n != "doc.go" {
			b.WriteString("- " + strings.TrimSuffix(n, ".go") + "\n")
		}
	}
	b.WriteString("\n## Views\n\n")
	filepath.WalkDir("resources/views", func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b.WriteString("- " + strings.TrimPrefix(p, "resources/views/") + "\n")
		}
		return nil
	})
	for _, doc := range []string{"docs/PRD.md", "docs/DESIGN.md"} {
		if _, err := os.Stat(doc); err == nil {
			b.WriteString("\nRead " + doc + " before changing features or design.\n")
		}
	}
	if err := os.MkdirAll("docs/ai", 0o755); err != nil {
		return err
	}
	if err := os.WriteFile("docs/ai/context.md", []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Println("Wrote docs/ai/context.md")
	return nil
}

// models lists structs in dir with their db columns and relations.
func models(dir string) []string {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, nil, 0)
	if err != nil {
		return nil
	}
	var out []string
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			for _, decl := range f.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok {
					continue
				}
				for _, spec := range gd.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					var cols []string
					for _, fld := range st.Fields.List {
						if fld.Tag == nil {
							if len(fld.Names) == 0 {
								cols = append(cols, "("+exprName(fld.Type)+")")
							}
							continue
						}
						tag := reflect.StructTag(strings.Trim(fld.Tag.Value, "`"))
						if c := tag.Get("db"); c != "" && c != "-" {
							cols = append(cols, c)
						}
						if r := tag.Get("rel"); r != "" && len(fld.Names) > 0 {
							cols = append(cols, fld.Names[0].Name+" "+strings.Split(r, ",")[0])
						}
					}
					out = append(out, ts.Name.Name+": "+strings.Join(cols, ", "))
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func exprName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.SelectorExpr:
		return exprName(x.X) + "." + x.Sel.Name
	case *ast.Ident:
		return x.Name
	}
	return "?"
}

// ---- arves make:doc ----

func makeDoc(args []string) error {
	mod, err := projectModule()
	if err != nil {
		return err
	}
	kind := "prd"
	if len(args) > 0 {
		kind = strings.ToLower(args[0])
	}
	stub := map[string]string{"prd": "docs/PRD.md.tmpl", "design": "docs/DESIGN.md.tmpl"}[kind]
	if stub == "" {
		return errs.New("ARV-CLI-001", "make:doc "+kind+" (use prd or design)")
	}
	out := "docs/" + strings.TrimSuffix(filepath.Base(stub), ".tmpl")
	if err := writeStub(out, stub, map[string]any{"Title": titleCase(filepath.Base(mod))}); err != nil {
		return err
	}
	fmt.Println("Created", out)
	return nil
}

// ---- arves install react|vue ----

func install(args []string) error {
	mod, err := projectModule()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return errs.New("ARV-CLI-001", "install (use react or vue)")
	}
	kind := strings.ToLower(args[0])
	if kind == "tailwind" {
		return installTailwind()
	}
	if kind != "react" && kind != "vue" {
		return installPackage(args)
	}
	data := map[string]any{"Kind": kind, "Module": strings.ToLower(filepath.Base(mod))}
	files := [][2]string{
		{"package.json", "frontend/package.json.tmpl"},
		{"vite.config.js", "frontend/vite.config.js.tmpl"},
		{"frontend/main.js", "frontend/main.js.tmpl"},
	}
	if kind == "react" {
		files = append(files, [2]string{"frontend/islands/Counter.jsx", "frontend/Counter.jsx.tmpl"})
	} else {
		files = append(files, [2]string{"frontend/islands/Counter.vue", "frontend/Counter.vue.tmpl"})
	}
	for _, f := range files {
		if err := writeStub(f[0], f[1], data); err != nil {
			return err
		}
		fmt.Println("Created", f[0])
	}
	appendLine(".gitignore", "node_modules/")
	appendLine(".gitignore", "public/build/")
	fmt.Printf(`
Next:
  npm install
  npm run build            (or: VITE_DEV_URL=http://localhost:5173 arves serve, with npm run dev)

In your layout, before </body>:
  {{vite "frontend/main.js"}}

Use a component anywhere in a view:
  <div data-island="Counter" data-props='{"start": 3}'></div>
`)
	return nil
}

func appendLine(path, line string) {
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), line) {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if len(b) > 0 && !strings.HasSuffix(string(b), "\n") {
		f.WriteString("\n")
	}
	f.WriteString(line + "\n")
}

// installPackage is filled in by the package system (stage 7).
var installPackage = func(args []string) error {
	return errs.New("ARV-CLI-001", "install "+args[0])
}
