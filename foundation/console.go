package foundation

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"text/tabwriter"

	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/database/seed"
	"github.com/Ardiputra614/arves-go/errs"
)

// Start runs the command given on the command line, or the web server when
// there is none. The arves CLI calls the app this way, for example
// `go run . migrate`. Commands: serve, migrate, migrate:rollback [steps],
// migrate:status, db:seed [name...], route:list.
func (a *App) Start() error {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "serve" {
		return a.Run()
	}
	ctx := context.Background()
	needDB := func() error {
		if a.DB == nil {
			return errs.New("ARV-CFG-001", "DB_CONNECTION")
		}
		return nil
	}
	switch args[0] {
	case "migrate":
		if err := needDB(); err != nil {
			return err
		}
		done, err := migrate.Up(ctx, a.DB)
		for _, n := range done {
			fmt.Println("migrated  ", n)
		}
		if err == nil && len(done) == 0 {
			fmt.Println("nothing to migrate")
		}
		return err
	case "migrate:rollback":
		if err := needDB(); err != nil {
			return err
		}
		steps := 1
		if len(args) > 1 {
			steps, _ = strconv.Atoi(args[1])
		}
		done, err := migrate.Down(ctx, a.DB, steps)
		for _, n := range done {
			fmt.Println("rolled back", n)
		}
		return err
	case "migrate:status":
		if err := needDB(); err != nil {
			return err
		}
		st, err := migrate.StatusOf(ctx, a.DB)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "MIGRATION\tBATCH")
		for _, s := range st {
			b := "pending"
			if s.Batch > 0 {
				b = strconv.Itoa(s.Batch)
			}
			fmt.Fprintf(w, "%s\t%s\n", s.Name, b)
		}
		return w.Flush()
	case "db:seed":
		if err := needDB(); err != nil {
			return err
		}
		if err := seed.Run(ctx, a.DB, args[1:]...); err != nil {
			return err
		}
		fmt.Println("seeded")
		return nil
	case "route:list":
		names := a.Router.Names()
		keys := make([]string, 0, len(names))
		for k := range names {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tPATH")
		for _, k := range keys {
			fmt.Fprintf(w, "%s\t%s\n", k, names[k])
		}
		return w.Flush()
	}
	return errs.New("ARV-CLI-001", args[0])
}
