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
  arves migrate                    run new migrations
  arves migrate:rollback [steps]   undo the last batch
  arves migrate:status
  arves db:seed [name...]
  arves route:list
  arves key:generate               write a new APP_KEY to .env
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
	case "make:controller", "make:model", "make:migration", "make:seeder", "make:middleware":
		return makeFile(cmd[len("make:"):], rest)
	case "migrate", "migrate:rollback", "migrate:status", "db:seed", "route:list":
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
