package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/Ardiputra614/arves-go/errs"
)

type makeData struct {
	Name, Snake, Plural, PluralName, Table, Stamp string
	API                                           bool
}

// makeFile writes a controller, model, migration, seeder or middleware.
func makeFile(kind string, args []string) error {
	mod, err := projectModule()
	if err != nil {
		return err
	}
	_ = mod
	var name string
	withMigration, api := false, apiProject()
	for _, a := range args {
		switch a {
		case "-m", "--migration":
			withMigration = true
		case "--api":
			api = true
		default:
			name = a
		}
	}
	if !nameRule.MatchString(name) {
		return errs.New("ARV-CLI-003", name)
	}
	d := makeData{Name: pascal(name), Snake: snakeCase(name), API: api, Stamp: time.Now().Format("2006_01_02_150405")}
	d.Plural = pluralize(d.Snake)
	d.PluralName = pascal(d.Plural)
	d.Table = d.Plural

	switch kind {
	case "controller":
		n := strings.TrimSuffix(d.Name, "Controller")
		d.Name, d.Snake = n, snakeCase(n)
		d.Plural = pluralize(d.Snake)
		return write("app/controllers/"+d.Snake+".go", "make/controller.go.tmpl", d)
	case "model":
		if err := write("app/models/"+d.Snake+".go", "make/model.go.tmpl", d); err != nil {
			return err
		}
		if withMigration {
			m := d
			m.Snake = "create_" + d.Table
			return write("database/migrations/"+m.Stamp+"_"+m.Snake+".go", "make/migration.go.tmpl", m)
		}
		return nil
	case "migration":
		d.Snake = snakeCase(name)
		d.Table = ""
		if t, ok := strings.CutPrefix(d.Snake, "create_"); ok {
			d.Table = t
		}
		return write("database/migrations/"+d.Stamp+"_"+d.Snake+".go", "make/migration.go.tmpl", d)
	case "seeder":
		return write("database/seeders/"+d.Snake+".go", "make/seeder.go.tmpl", d)
	case "middleware":
		return write("app/middleware/"+d.Snake+".go", "make/middleware.go.tmpl", d)
	}
	return errs.New("ARV-CLI-001", "make:"+kind)
}

func write(path, stub string, d makeData) error {
	if err := writeStub(path, stub, d); err != nil {
		return err
	}
	fmt.Println("Created", path)
	return nil
}

var moduleLine = regexp.MustCompile(`^module\s+(\S+)`)

// projectModule reads the module path from go.mod and checks it is an
// ARVES GO project.
func projectModule() (string, error) {
	f, err := os.Open("go.mod")
	if err != nil {
		return "", errs.New("ARV-CLI-004")
	}
	defer f.Close()
	mod, uses := "", false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		if m := moduleLine.FindStringSubmatch(l); m != nil {
			mod = m[1]
		}
		if strings.Contains(l, "github.com/Ardiputra614/arves-go") {
			uses = true
		}
	}
	if mod == "" || (!uses && mod != "github.com/Ardiputra614/arves-go") {
		return "", errs.New("ARV-CLI-004")
	}
	return mod, nil
}

func apiProject() bool {
	b, err := os.ReadFile(filepath.Join(".", ".env"))
	return err == nil && strings.Contains(string(b), "APP_API=true")
}

func pascal(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' })
	for i, p := range parts {
		r := []rune(p)
		r[0] = unicode.ToUpper(r[0])
		parts[i] = string(r)
	}
	return strings.Join(parts, "")
}

func snakeCase(s string) string {
	var b strings.Builder
	rs := []rune(strings.ReplaceAll(s, "-", "_"))
	for i, r := range rs {
		if unicode.IsUpper(r) {
			if i > 0 && rs[i-1] != '_' && (unicode.IsLower(rs[i-1]) || (i+1 < len(rs) && unicode.IsLower(rs[i+1]))) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func pluralize(s string) string {
	switch {
	case strings.HasSuffix(s, "y") && len(s) > 1 && !strings.ContainsRune("aeiou", rune(s[len(s)-2])):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}
	return s + "s"
}
