package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/Ardiputra614/arves-go/errs"
)

const providersFile = "app/providers/providers.go"

// trusted sources need no warning; anything else asks for --yes first.
var trusted = []string{"github.com/Ardiputra614/"}

// official are packages kept in the framework repo but outside the core,
// installed by short name: arves install telegram.
var official = map[string]string{
	"fcm":       "github.com/Ardiputra614/arves-go/packages/fcm",
	"payment":   "github.com/Ardiputra614/arves-go/packages/payment",
	"telegram":  "github.com/Ardiputra614/arves-go/packages/telegram",
	"wagateway": "github.com/Ardiputra614/arves-go/packages/wagateway",
	"whatsapp":  "github.com/Ardiputra614/arves-go/packages/whatsapp",
}

// expand turns a short name (with an optional @version) into its module path.
func expand(pkg string) string {
	name, ver, hasVer := strings.Cut(pkg, "@")
	if full, ok := official[name]; ok {
		if hasVer {
			return full + "@" + ver
		}
		return full
	}
	return pkg
}

// manifest is arves-package.json at the root of a package.
type manifest struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Register    string            `json:"register"`
	Env         map[string]string `json:"env"`
	Notes       string            `json:"notes"`
}

func init() { installPackage = installThirdParty }

func ensureProviders(mod string) error {
	if _, err := os.Stat(providersFile); err == nil {
		return nil
	}
	if err := writeStub(providersFile, "common/providers.go.tmpl", map[string]any{"Module": mod}); err != nil {
		return err
	}
	fmt.Println("Created", providersFile, "- call providers.Register(app) in main.go after the routes")
	return nil
}

// addProvider adds an import and a Register call at the marker lines.
func addProvider(importPath, alias, call string) error {
	b, err := os.ReadFile(providersFile)
	if err != nil {
		return err
	}
	s := string(b)
	imp := fmt.Sprintf("%s %q", alias, importPath)
	if strings.Contains(s, imp) {
		return nil
	}
	s = strings.Replace(s, "\t// arves:imports", "\t"+imp+"\n\t// arves:imports", 1)
	s = strings.Replace(s, "\t// arves:register", "\t"+call+"\n\t// arves:register", 1)
	return os.WriteFile(providersFile, []byte(s), 0o644)
}

func removeProvider(importPath string) (bool, error) {
	b, err := os.ReadFile(providersFile)
	if err != nil {
		return false, err
	}
	var out []string
	alias, found := "", false
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, fmt.Sprintf("%q", importPath)) {
			alias, found = strings.Fields(l)[0], true
			continue
		}
		if alias != "" && strings.Contains(strings.TrimSpace(l), alias+".Register(app)") {
			continue
		}
		out = append(out, l)
	}
	if !found {
		return false, nil
	}
	return true, os.WriteFile(providersFile, []byte(strings.Join(out, "\n")), 0o644)
}

func aliasFor(importPath string) string {
	base := path.Base(importPath)
	if strings.HasPrefix(base, "v") && len(base) <= 3 {
		base = path.Base(path.Dir(importPath))
	}
	var b strings.Builder
	for _, r := range base {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String() + "pkg"
}

// installPanel sets up ARVES Panel, which ships inside the framework.
func installPanel(mod string) error {
	if err := ensureProviders(mod); err != nil {
		return err
	}
	if err := writeStub("app/panel/panel.go", "panel/panel.go.tmpl", map[string]any{"Module": mod}); err != nil {
		return err
	}
	fmt.Println("Created app/panel/panel.go")
	if err := addProvider(mod+"/app/panel", "adminpanel", "adminpanel.Register(app)"); err != nil {
		return err
	}
	appendLine(".env", "PANEL_ADMIN_IDS=1")
	appendLine(".env.example", "PANEL_ADMIN_IDS=")
	fmt.Print(`
ARVES Panel is installed at /admin.
  - Users listed in PANEL_ADMIN_IDS (in .env) may open it. It needs logins: arves make:auth
  - Add a page for a model: arves make:resource Product
  - Run: arves migrate   (panel_activities table)
`)
	return nil
}

// installThirdParty adds a Go module that follows the ARVES package layout.
func installThirdParty(args []string) error {
	mod, err := projectModule()
	if err != nil {
		return err
	}
	pkg, yes := args[0], false
	for _, a := range args[1:] {
		yes = yes || a == "--yes" || a == "-y"
	}
	if pkg == "panel" {
		return installPanel(mod)
	}
	pkg = expand(pkg)
	if !strings.Contains(pkg, "/") || strings.ContainsAny(pkg, " ;|&$`") {
		return errs.New("ARV-CLI-003", pkg)
	}
	modPath, _, _ := strings.Cut(pkg, "@")
	known := false
	for _, t := range trusted {
		known = known || strings.HasPrefix(modPath, t)
	}
	if !known && !yes {
		fmt.Printf("%s is not an official ARVES GO package.\n", modPath)
		fmt.Println("A package runs code inside your app with full access. Read its source first:")
		fmt.Println("  https://" + modPath)
		fmt.Println("Then run again with --yes to install it.")
		return errs.New("ARV-PKG-001", modPath)
	}
	if !strings.Contains(pkg, "@") {
		pkg += "@latest"
	}
	if out, err := exec.Command("go", "get", pkg).CombinedOutput(); err != nil {
		return fmt.Errorf("go get %s: %s", pkg, strings.TrimSpace(string(out)))
	}
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", modPath).Output()
	if err != nil {
		return err
	}
	var m manifest
	raw, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(dir)), "arves-package.json"))
	if err != nil {
		return errs.New("ARV-PKG-002", modPath)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return errs.New("ARV-PKG-002", modPath)
	}
	if m.Register == "" {
		m.Register = "Register"
	}
	if err := ensureProviders(mod); err != nil {
		return err
	}
	alias := aliasFor(modPath)
	if err := addProvider(modPath, alias, alias+"."+m.Register+"(app)"); err != nil {
		return err
	}
	for k, v := range m.Env {
		appendLine(".env.example", k+"="+v)
	}
	exec.Command("go", "mod", "tidy").Run()
	fmt.Printf("Installed %s", modPath)
	if m.Description != "" {
		fmt.Printf(": %s", m.Description)
	}
	fmt.Println()
	if m.Notes != "" {
		fmt.Println(m.Notes)
	}
	return nil
}

// remove takes a package out of providers.go and go.mod.
func remove(args []string) error {
	mod, err := projectModule()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return errs.New("ARV-CLI-001", "remove (name a package)")
	}
	target := expand(args[0])
	if target == "panel" {
		target = mod + "/app/panel"
	}
	ok, err := removeProvider(target)
	if err != nil {
		return err
	}
	if !ok {
		return errs.New("ARV-PKG-003", args[0])
	}
	if args[0] == "panel" {
		fmt.Println("Removed the panel from providers. app/panel is kept; delete it when you no longer need it.")
	} else {
		exec.Command("go", "mod", "tidy").Run()
		fmt.Println("Removed", target)
	}
	return nil
}

// makePackage scaffolds a package that others can install with arves install.
func makePackage(args []string) error {
	if len(args) == 0 || !strings.Contains(args[0], "/") {
		return errs.New("ARV-CLI-003", strings.Join(args, " ")+" (use a module path like github.com/you/arves-hello)")
	}
	modPath := args[0]
	pkg := strings.TrimPrefix(aliasFor(modPath), "")
	pkg = strings.TrimSuffix(pkg, "pkg")
	pkg = strings.TrimPrefix(pkg, "arves")
	if pkg == "" {
		pkg = "pkg"
	}
	dir := path.Base(modPath)
	if _, err := os.Stat(dir); err == nil {
		return errs.New("ARV-CLI-002", dir)
	}
	data := map[string]any{"Module": modPath, "Pkg": pkg}
	for out, stub := range map[string]string{
		"go.mod":             "package/gomod.tmpl",
		"register.go":        "package/register.go.tmpl",
		"arves-package.json": "package/manifest.json.tmpl",
	} {
		if err := writeStub(filepath.Join(dir, out), stub, data); err != nil {
			return err
		}
	}
	fmt.Printf("Created %s. Push it to %s, then install it in an app with:\n  arves install %s --yes\n", dir, modPath, modPath)
	return nil
}

// makeResource writes a panel resource for a model, with columns guessed
// from the model's fields, and adds it to app/panel/panel.go.
func makeResource(args []string) error {
	mod, err := projectModule()
	if err != nil {
		return err
	}
	if len(args) == 0 || !nameRule.MatchString(args[0]) {
		return errs.New("ARV-CLI-003", strings.Join(args, " "))
	}
	if _, err := os.Stat("app/panel/panel.go"); err != nil {
		return errs.New("ARV-PKG-004")
	}
	name := pascal(args[0])
	type col struct {
		Col, Name string
		Search    bool
	}
	type fld struct {
		Kind, Name string
		Required   bool
	}
	var cols []col
	var fields []fld
	for _, f := range modelFields("app/models", name) {
		switch {
		case f.col == "id" || f.col == "created_at" || f.col == "updated_at" || f.col == "deleted_at" || f.col == "password":
		case f.typ == "string":
			cols = append(cols, col{"Text", f.col, true})
			kind := "TextInput"
			if strings.Contains(f.col, "email") {
				kind = "EmailInput"
			}
			if strings.Contains(f.col, "description") || strings.Contains(f.col, "body") || strings.Contains(f.col, "note") {
				kind = "Textarea"
			}
			fields = append(fields, fld{kind, f.col, true})
		case f.typ == "bool":
			cols = append(cols, col{"Bool", f.col, false})
			fields = append(fields, fld{"Toggle", f.col, false})
		case strings.Contains(f.typ, "int") || strings.Contains(f.typ, "float"):
			kind, c := "NumberInput", "Text"
			if strings.Contains(f.col, "price") || strings.Contains(f.col, "harga") || strings.Contains(f.col, "total") || strings.Contains(f.col, "amount") {
				kind, c = "MoneyInput", "Money"
			}
			cols = append(cols, col{c, f.col, false})
			fields = append(fields, fld{kind, f.col, true})
		case strings.Contains(f.typ, "Time"):
			cols = append(cols, col{"Date", f.col, false})
			fields = append(fields, fld{"DateInput", f.col, false})
		}
	}
	if len(cols) == 0 {
		return errs.New("ARV-PKG-005", name)
	}
	lower := strings.ToLower(name[:1]) + name[1:]
	data := map[string]any{"Module": mod, "Name": name, "Lower": lower, "Label": titleCase(snakeCase(name)), "Cols": cols, "Fields": fields}
	out := "app/panel/" + snakeCase(name) + "_resource.go"
	if err := writeStub(out, "panel/resource.go.tmpl", data); err != nil {
		return err
	}
	b, _ := os.ReadFile("app/panel/panel.go")
	s := strings.Replace(string(b), "\t// arves:resources", "\t"+lower+"Resource(p)\n\t// arves:resources", 1)
	if err := os.WriteFile("app/panel/panel.go", []byte(s), 0o644); err != nil {
		return err
	}
	fmt.Println("Created", out, "and added it to app/panel/panel.go")
	return nil
}

type modelField struct {
	col, typ, name string
	ptr, hidden    bool
}

func modelFields(dir, name string) []modelField {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, nil, 0)
	if err != nil {
		return nil
	}
	var out []modelField
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				ts, ok := n.(*ast.TypeSpec)
				if !ok || ts.Name.Name != name {
					return true
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					return false
				}
				for _, fl := range st.Fields.List {
					if fl.Tag == nil || len(fl.Names) == 0 {
						continue
					}
					tag := reflect.StructTag(strings.Trim(fl.Tag.Value, "`"))
					if c := tag.Get("db"); c != "" && c != "-" && tag.Get("rel") == "" {
						_, ptr := fl.Type.(*ast.StarExpr)
						out = append(out, modelField{col: c, typ: exprType(fl.Type), name: fl.Names[0].Name, ptr: ptr, hidden: tag.Get("json") == "-"})
					}
				}
				return false
			})
		}
	}
	return out
}

func exprType(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.StarExpr:
		return exprType(x.X)
	case *ast.SelectorExpr:
		return exprType(x.X) + "." + x.Sel.Name
	}
	return "?"
}
