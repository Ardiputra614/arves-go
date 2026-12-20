package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"

	"github.com/Ardiputra614/arves-go/errs"
)

// explain prints the long form of an error code: arves explain ARV-DB-004.
// With no code it lists every code.
func explain(args []string) error {
	lang := envValue(".env", "APP_LANG")
	var code string
	for _, a := range args {
		switch a {
		case "--id":
			lang = "id"
		case "--en":
			lang = "en"
		default:
			code = strings.ToUpper(a)
		}
	}
	if code == "" {
		for _, c := range errs.Codes() {
			fmt.Println(c)
		}
		return nil
	}
	text, ok := errs.Explain(code, lang)
	if !ok {
		return errs.New("ARV-CLI-008", code)
	}
	fmt.Print(text)
	return nil
}

// restorable lists the built-in files that can be written again from the
// templates inside arves. .env, go.mod and your code are never in it.
func restorable(api bool) map[string]string {
	m := map[string]string{
		"AGENTS.md":                "common/AGENTS.md.tmpl",
		"CLAUDE.md":                "common/CLAUDE.md.tmpl",
		".env.example":             "common/env.tmpl",
		".gitignore":               "common/gitignore.tmpl",
		"docs/ai/README.md":        "common/ai-readme.md.tmpl",
		"Dockerfile":               "deploy/Dockerfile.tmpl",
		".dockerignore":            "deploy/dockerignore.tmpl",
		".github/workflows/ci.yml": "deploy/ci.yml.tmpl",
	}
	if !api {
		m["resources/views/layouts/app.html"] = "web/layout.html.tmpl"
		m["public/app.css"] = "web/app.css.tmpl"
		m["resources/css/app.css"] = "web/tailwind.css.tmpl"
	}
	return m
}

// projectData rebuilds the template data of an existing project.
func projectData() (project, error) {
	mod, err := projectModule()
	if err != nil {
		return project{}, err
	}
	wd, _ := os.Getwd()
	name := filepath.Base(wd)
	p := project{Name: name, Title: titleCase(name), Module: mod, API: apiProject(), Lang: "en"}
	if l := envValue(".env", "APP_LANG"); l != "" {
		p.Lang = l
	}
	p.DB = envValue(".env", "DB_CONNECTION")
	if d, ok := dbDefaults[p.DB]; ok {
		p.DSN = d[0]
		if strings.Contains(d[0], "%s") {
			p.DSN = fmt.Sprintf(d[0], strings.ReplaceAll(mod, "-", "_"))
		}
	}
	p.Docs = projectDocs()
	p.Tailwind = usesTailwind()
	return p, nil
}

// projectDocs lists Markdown files under docs/ for AGENTS.md.
func projectDocs() []string {
	var out []string
	filepath.WalkDir("docs", func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".md") {
			out = append(out, filepath.ToSlash(path))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// restoreFiles handles doctor --fix (write every missing built-in file),
// file:restore <file> [--force] and agents:update.
func restoreFiles(cmd string, args []string) error {
	p, err := projectData()
	if err != nil {
		return err
	}
	files := restorable(p.API)
	switch cmd {
	case "agents:update":
		return agentsUpdate(p)
	case "file:restore":
		force, file := false, ""
		for _, a := range args {
			if a == "--force" {
				force = true
			} else {
				file = filepath.ToSlash(filepath.Clean(a))
			}
		}
		stub, ok := files[file]
		if !ok {
			names := make([]string, 0, len(files))
			for f := range files {
				names = append(names, f)
			}
			sort.Strings(names)
			return errs.New("ARV-CLI-009", file, strings.Join(names, ", "))
		}
		if _, err := os.Stat(file); err == nil {
			if !force {
				return errs.New("ARV-CLI-005", file)
			}
			if err := os.Rename(file, file+".bak"); err != nil {
				return err
			}
			fmt.Println("Saved the old file as", file+".bak")
		}
		return restoreOne(file, stub, p)
	default: // doctor:fix
		names := make([]string, 0, len(files))
		for f := range files {
			names = append(names, f)
		}
		sort.Strings(names)
		n := 0
		for _, f := range names {
			if _, err := os.Stat(f); err == nil {
				continue
			}
			if err := restoreOne(f, files[f], p); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			fmt.Println("All built-in files are there.")
		}
		return nil
	}
}

func restoreOne(file, stub string, p project) error {
	if file == ".env.example" {
		p.Key = ""
	}
	if err := writeStub(file, stub, p); err != nil {
		return err
	}
	fmt.Println("Restored", file)
	return nil
}

var agentsBlock = regexp.MustCompile(`(?s)<!-- arves:start.*?<!-- arves:end -->`)

// agentsUpdate rewrites the built-in part of AGENTS.md (between the arves
// markers) and leaves your own notes as they are.
func agentsUpdate(p project) error {
	old, err := os.ReadFile("AGENTS.md")
	if err != nil {
		return restoreOne("AGENTS.md", "common/AGENTS.md.tmpl", p)
	}
	if !agentsBlock.Match(old) {
		return errs.New("ARV-CLI-010")
	}
	src, err := fs.ReadFile(stubs, "stubs/common/AGENTS.md.tmpl")
	if err != nil {
		return err
	}
	t, err := template.New("agents").Delims("[[", "]]").Parse(string(src))
	if err != nil {
		return err
	}
	var fresh bytes.Buffer
	if err := t.Execute(&fresh, p); err != nil {
		return err
	}
	block := agentsBlock.Find(fresh.Bytes())
	out := agentsBlock.ReplaceAllLiteral(old, block)
	if bytes.Equal(out, old) {
		fmt.Println("AGENTS.md is up to date.")
		return nil
	}
	if err := os.WriteFile("AGENTS.md", out, 0o644); err != nil {
		return err
	}
	fmt.Println("Updated the built-in part of AGENTS.md; your notes below it are unchanged.")
	return nil
}

// keyRotate makes a new APP_KEY and moves the old one to APP_PREVIOUS_KEYS,
// so data encrypted and links signed with it keep working.
func keyRotate(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(b), "\n")
	oldKey, keyAt, prevAt := "", -1, -1
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "APP_KEY="):
			oldKey, keyAt = strings.TrimPrefix(l, "APP_KEY="), i
		case strings.HasPrefix(l, "APP_PREVIOUS_KEYS="):
			prevAt = i
		}
	}
	if oldKey == "" {
		return keyGenerate(path)
	}
	lines[keyAt] = "APP_KEY=" + newKey()
	prev := oldKey
	if prevAt >= 0 {
		if have := strings.TrimPrefix(lines[prevAt], "APP_PREVIOUS_KEYS="); have != "" {
			prev = oldKey + "," + have
		}
		lines[prevAt] = "APP_PREVIOUS_KEYS=" + prev
	} else {
		lines = append(lines[:keyAt+1], append([]string{"APP_PREVIOUS_KEYS=" + prev}, lines[keyAt+1:]...)...)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		return err
	}
	fmt.Println("New APP_KEY written; the old one is in APP_PREVIOUS_KEYS so existing data still opens.")
	fmt.Println("Remove it from APP_PREVIOUS_KEYS once sessions and links made with it have expired.")
	return nil
}

// runTests runs go test with a fresh in-memory SQLite database, so tests
// never touch the database in .env.
func runTests(args []string) error {
	if _, err := projectModule(); err != nil {
		return err
	}
	if len(args) == 0 {
		args = []string{"./..."}
	}
	c := exec.Command("go", append([]string{"test"}, args...)...)
	c.Env = append(os.Environ(),
		"APP_ENV=testing", "DB_CONNECTION=sqlite",
		"DB_DSN=file:arves_test?mode=memory&cache=shared&_pragma=foreign_keys(1)",
		"MAIL_DRIVER=log", "QUEUE_DRIVER=memory", "LOG_LEVEL=error")
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			os.Exit(1)
		}
		return err
	}
	return nil
}

// codemod is one automatic code change made by arves upgrade.
type codemod struct {
	file, why string
	from      *regexp.Regexp
	to        string
}

var codemods = []codemod{
	{"main.go", "routes.Web and routes.API now receive the app (v0.4)", regexp.MustCompile(`routes\.(Web|API)\(app\.Router\)`), "routes.$1(app)"},
	{"routes/web.go", "routes.Web receives the app (v0.4)", regexp.MustCompile(`func Web\(r \*router\.Router\) \{`), "func Web(app *foundation.App) {\n\tr := app.Router"},
	{"routes/api.go", "routes.API receives the app (v0.4)", regexp.MustCompile(`func API\(r \*router\.Router\) \{`), "func API(app *foundation.App) {\n\tr := app.Router"},
}

// upgrade moves the project to the newest ARVES GO, applies the code changes
// it knows how to make, and prints what is left to do by hand.
func upgrade(args []string) error {
	if _, err := projectModule(); err != nil {
		return err
	}
	version := "latest"
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--to="); ok {
			version = v
		}
	}
	if !hasReplace() {
		if out, err := exec.Command("go", "get", "github.com/Ardiputra614/arves-go@"+version).CombinedOutput(); err != nil {
			return fmt.Errorf("go get: %s", strings.TrimSpace(string(out)))
		}
	}
	changed := 0
	for _, m := range codemods {
		b, err := os.ReadFile(m.file)
		if err != nil || !m.from.Match(b) {
			continue
		}
		out := m.from.ReplaceAll(b, []byte(m.to))
		if strings.HasPrefix(m.file, "routes/") {
			routerImport := []byte("\t\"github.com/Ardiputra614/arves-go/router\"\n")
			repl := "\t\"github.com/Ardiputra614/arves-go/foundation\"\n"
			if bytes.Count(out, []byte("router.")) > 0 { // still used, for example in Group callbacks
				repl += string(routerImport)
			}
			out = bytes.Replace(out, routerImport, []byte(repl), 1)
		}
		if err := os.WriteFile(m.file, out, 0o644); err != nil {
			return err
		}
		fmt.Printf("Changed %s: %s\n", m.file, m.why)
		changed++
	}
	exec.Command("gofmt", "-w", ".").Run()
	if out, err := exec.Command("go", "mod", "tidy").CombinedOutput(); err != nil {
		fmt.Println("Run go mod tidy:", strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("go", "build", "./...").CombinedOutput(); err != nil {
		fmt.Printf("\nThe project does not build yet. Fix these by hand (see docs/upgrade.md in ARVES GO):\n%s\n", out)
		return nil
	}
	if out, err := exec.Command("go", "vet", "./...").CombinedOutput(); err != nil {
		fmt.Printf("\ngo vet found problems:\n%s\n", out)
		return nil
	}
	fmt.Printf("Upgrade done: %d automatic changes, the project builds. Run arves agents:update and your tests.\n", changed)
	return nil
}

func hasReplace() bool {
	f, err := os.Open("go.mod")
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.HasPrefix(strings.TrimSpace(sc.Text()), "replace github.com/Ardiputra614/arves-go") {
			return true
		}
	}
	return false
}

// envValue reads one value from a .env file, or "".
func envValue(path, key string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), key+"="); ok {
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}
