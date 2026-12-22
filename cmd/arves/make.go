package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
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
	if kind == "view" {
		return makeView(name)
	}
	if !nameRule.MatchString(name) {
		return errs.New("ARV-CLI-003", name)
	}
	defer func() {
		switch kind {
		case "job", "mail", "notification", "event", "channel", "widget":
			exec.Command("go", "mod", "tidy").Run() // the new file may import more of ARVES GO
		}
	}()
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
	case "job":
		if err := write("app/jobs/"+d.Snake+".go", "make/job.go.tmpl", d); err != nil {
			return err
		}
		fmt.Printf("\nJobs register themselves; make sure main.go imports them:\n\n\t_ \"%s/app/jobs\"\n\nSet QUEUE_DRIVER=database and run: arves queue:work\n", mod)
		return nil
	case "mail":
		return write("app/mails/"+d.Snake+".go", "make/mail.go.tmpl", d)
	case "notification":
		return write("app/notifications/"+d.Snake+".go", "make/notification.go.tmpl", d)
	case "event":
		return write("app/events/"+d.Snake+".go", "make/event.go.tmpl", d)
	case "channel":
		return write("app/channels/"+d.Snake+".go", "make/channel.go.tmpl", d)
	case "request":
		return write("app/requests/"+d.Snake+".go", "make/request.go.tmpl", d)
	case "component":
		return write("resources/views/components/"+d.Snake+".html", "make/component.html.tmpl", d)
	case "widget":
		if _, err := os.Stat("app/panel"); err != nil {
			return errs.New("ARV-PKG-004", "panel")
		}
		return write("app/panel/"+d.Snake+"_widget.go", "make/widget.go.tmpl", d)
	}
	return errs.New("ARV-CLI-001", "make:"+kind)
}

// makeAuth writes the users table, User model, AuthController and the login
// and register pages.
func makeAuth() error {
	mod, err := projectModule()
	if err != nil {
		return err
	}
	data := map[string]any{"Module": mod, "Stamp": time.Now().Format("2006_01_02_150405"), "API": apiProject()}
	files := [][2]string{
		{"database/migrations/" + data["Stamp"].(string) + "_create_users_table.go", "auth/migration.go.tmpl"},
		{"app/models/user.go", "auth/user.go.tmpl"},
		{"app/controllers/auth.go", "auth/controller.go.tmpl"},
	}
	if !apiProject() {
		files = append(files,
			[2]string{"resources/views/auth/login.html", "auth/login.html.tmpl"},
			[2]string{"resources/views/auth/register.html", "auth/register.html.tmpl"},
			[2]string{"resources/views/auth/verify.html", "auth/verify.html.tmpl"},
			[2]string{"resources/views/auth/forgot.html", "auth/forgot.html.tmpl"},
			[2]string{"resources/views/auth/reset.html", "auth/reset.html.tmpl"},
			[2]string{"resources/views/auth/confirm.html", "auth/confirm.html.tmpl"})
	}
	for _, f := range files {
		if err := writeStub(f[0], f[1], data); err != nil {
			return err
		}
		fmt.Println("Created", f[0])
	}
	if out, err := exec.Command("go", "mod", "tidy").CombinedOutput(); err != nil {
		fmt.Println("Run go mod tidy:", strings.TrimSpace(string(out)))
	}
	fmt.Print(`
Add these routes to routes/web.go:

	a := controllers.AuthController{App: app}
	r.Group("", func(r *router.Router) {
		r.Use(auth.Track(app.DB)) // logged-in devices, can be logged out
		r.Group("", func(g *router.Router) {
			g.Use(auth.Guest("/"), middleware.RateLimit(10, time.Minute, nil))
			g.Get("/register", a.ShowRegister).Name("register")
			g.Post("/register", a.Register)
			g.Get("/login", a.ShowLogin).Name("login")
			g.Post("/login", a.Login)
			g.Get("/password/forgot", a.ShowForgot).Name("password.forgot")
			g.Post("/password/forgot", a.SendReset)
			g.Get("/password/reset/{id}/{hash}", a.ShowReset).Name("password.reset")
			g.Post("/password/reset/{id}/{hash}", a.Reset)
		})
		r.Post("/logout", a.Logout).Name("logout")
		r.Get("/email/verify/{id}/{hash}", a.Verify).Name("verification.verify")
		r.Group("", func(g *router.Router) {
			g.Use(auth.Required("/login"))
			g.Get("/email/verify", a.VerifyNotice).Name("verification.notice")
			g.Get("/password/confirm", a.ShowConfirm).Name("password.confirm")
			g.Post("/password/confirm", a.Confirm)
			g.Group("", func(l *router.Router) {
				l.Use(middleware.RateLimit(6, time.Minute, nil))
				l.Post("/email/verification-notification", a.Resend)
			})
		})
	})

Pages that need a verified email, and steps that need the password again:

	r.Group("/akun", func(g *router.Router) {
		g.Use(auth.Track(app.DB), auth.Required("/login"), auth.Verified("/email/verify", a.IsVerified))
		g.Group("/hapus", func(d *router.Router) {
			d.Use(auth.PasswordConfirmed("/password/confirm", 3*time.Hour))
		})
	})

Put auth.Track(app.DB) on every group with logged-in pages: a password reset
then logs out all devices, and auth.Devices, auth.LogoutOthers and
auth.LogoutDevice work. To block users, add auth.Active.

Set MAIL_DRIVER=smtp and APP_URL in .env so the verify email is really sent.

Then run: arves migrate
`)
	return nil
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

var viewRule = regexp.MustCompile(`^[a-z0-9_-]+(/[a-z0-9_-]+)*$`)

// makeView writes resources/views/<name>.html; name may have folders such as
// products/index.
func makeView(name string) error {
	if !viewRule.MatchString(name) {
		return errs.New("ARV-CLI-003", name)
	}
	return write("resources/views/"+name+".html", "make/view.html.tmpl", makeData{Name: name})
}

type resField struct{ Name, Type, JSON string }

// makeAPIResource writes app/resources/<model>.go from the model's fields,
// leaving out fields tagged json:"-" (such as passwords).
func makeAPIResource(args []string) error {
	mod, err := projectModule()
	if err != nil {
		return err
	}
	if len(args) == 0 || !nameRule.MatchString(args[0]) {
		return errs.New("ARV-CLI-003", strings.Join(args, " "))
	}
	name := pascal(args[0])
	fields := modelFields("app/models", name)
	if fields == nil {
		return errs.New("ARV-CLI-011", name)
	}
	basic := map[string]bool{"string": true, "int": true, "int64": true, "int32": true, "float64": true, "float32": true, "bool": true, "time.Time": true}
	var out []resField
	hasTime := true // CreatedAt and UpdatedAt
	skipped := []string{}
	for _, f := range fields {
		switch {
		case f.hidden || f.col == "id" || f.col == "created_at" || f.col == "updated_at" || f.col == "deleted_at":
			continue
		case !basic[f.typ]:
			skipped = append(skipped, f.name)
			continue
		}
		t := f.typ
		if f.ptr {
			t = "*" + t
		}
		out = append(out, resField{Name: f.name, Type: t, JSON: f.col})
	}
	d := map[string]any{"Module": mod, "Name": name, "Snake": snakeCase(name), "Fields": out, "Time": hasTime}
	if err := writeStub("app/resources/"+snakeCase(name)+".go", "make/api_resource.go.tmpl", d); err != nil {
		return err
	}
	exec.Command("gofmt", "-w", "app/resources/"+snakeCase(name)+".go").Run()
	fmt.Println("Created app/resources/" + snakeCase(name) + ".go")
	if len(skipped) > 0 {
		fmt.Println("Left out (not a plain type; add them by hand if the API should show them):", strings.Join(skipped, ", "))
	}
	return nil
}
