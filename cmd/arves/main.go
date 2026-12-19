// Command arves is the ARVES GO command line tool.
//
//	go install github.com/Ardiputra614/arves-go/cmd/arves@latest
//	arves new toko
//	cd toko && arves serve
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/Ardiputra614/arves-go/errs"
)

// Version is the version of the arves tool and of new projects' framework.
var Version = "v0.3.0"

const help = `ARVES GO %s

Usage:
  arves new <name> [--api] [--db sqlite|postgres|mysql|mariadb|sqlserver] [--lang en|id]
  arves serve                      run the app and restart it when files change
  arves make:controller <Name> [--api]
  arves make:model <Name> [-m]     -m also makes a migration
  arves make:migration <name>      for example create_products
  arves make:seeder <Name>
  arves make:middleware <Name>
  arves make:auth                  users table, login, register and logout
  arves migrate                    run new migrations
  arves migrate:rollback [steps]   undo the last batch
  arves migrate:status
  arves db:seed [name...]
  arves route:list
  arves queue:work                 process background jobs (QUEUE_DRIVER=database)
  arves schedule:work              run scheduled tasks
  arves backup:run | backup:list | backup:restore <file>
  arves down [secret] | up         maintenance mode
  arves key:generate               write a new APP_KEY to .env
  arves check [--install-hook]     find mistakes and risky settings before production
  arves doctor                     check your machine and project setup
  arves build [out]                build a small production binary (and the frontend)
  arves context                    write docs/ai/context.md for AI agents
  arves make:doc prd|design        optional docs/PRD.md or docs/DESIGN.md
  arves install react|vue          optional frontend islands with Vite
  arves install panel              ARVES Panel admin at /admin
  arves install <module> [--yes]   a third-party package (asks first for unknown sources)
  arves remove <package>
  arves make:resource <Model>      a panel page for a model
  arves make:package <module>      start a package others can install
  arves version
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		errs.Exit(err)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Printf(help, Version)
		return nil
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Printf(help, Version)
		return nil
	case "version", "-v", "--version":
		fmt.Println("arves", Version)
		return nil
	case "new":
		return newProject(rest)
	case "serve":
		return serve()
	case "key:generate":
		return keyGenerate(".env")
	case "check":
		return check(rest)
	case "doctor":
		return doctor()
	case "build":
		return build(rest)
	case "context":
		return writeContext()
	case "make:doc":
		return makeDoc(rest)
	case "install":
		return install(rest)
	case "remove":
		return remove(rest)
	case "make:resource":
		return makeResource(rest)
	case "make:package":
		return makePackage(rest)
	case "make:auth":
		return makeAuth()
	case "down":
		return maintenance(true, rest)
	case "up":
		return maintenance(false, rest)
	case "make:controller", "make:model", "make:migration", "make:seeder", "make:middleware":
		return makeFile(cmd[len("make:"):], rest)
	case "migrate", "migrate:rollback", "migrate:status", "db:seed", "route:list",
		"queue:work", "schedule:work", "backup:run", "backup:list", "backup:restore":
		if _, err := projectModule(); err != nil {
			return err
		}
		return goRun(append([]string{cmd}, rest...)...)
	}
	return errs.New("ARV-CLI-001", cmd)
}

// goRun runs the app in the current folder with a command, for example
// `go run . migrate`, so the app's own migrations and seeders are used.
func goRun(args ...string) error {
	c := exec.Command("go", append([]string{"run", "."}, args...)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			os.Exit(1) // the app already printed its error
		}
		return err
	}
	return nil
}

// maintenance turns maintenance mode on or off by writing or removing
// storage/framework/down. The optional secret lets you in with /?secret=...
func maintenance(on bool, args []string) error {
	if _, err := projectModule(); err != nil {
		return err
	}
	file := filepath.Join("storage", "framework", "down")
	if !on {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			return err
		}
		fmt.Println("The app is live again.")
		return nil
	}
	secret := ""
	if len(args) > 0 {
		secret = args[0]
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(secret), 0o600); err != nil {
		return err
	}
	fmt.Println("The app is in maintenance mode.")
	if secret != "" {
		fmt.Println("Open /?secret=" + secret + " to use it anyway.")
	}
	return nil
}
