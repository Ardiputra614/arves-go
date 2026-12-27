package foundation

import (
	"bufio"
	"context"
	"fmt"
	"github.com/Ardiputra614/arves-go/api"
	"github.com/Ardiputra614/arves-go/database"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"os/signal"
	"syscall"

	"github.com/Ardiputra614/arves-go/backup"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/database/seed"
	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/queue"
)

// Start runs the command given on the command line, or the web server when
// there is none. The arves CLI calls the app this way, for example
// `go run . migrate`. Commands: serve, migrate, migrate:rollback [steps],
// migrate:status, db:seed [name...], route:list, time:utc --from=+07:00.
func (a *App) Start() error {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "serve" {
		return a.Run()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if fn, ok := a.commands[args[0]]; ok {
		return fn(a, args[1:])
	}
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
	case "migrate:fresh":
		if err := needDB(); err != nil {
			return err
		}
		if a.Config.IsProduction() && !hasFlag(args, "--force") {
			return errs.New("ARV-CLI-006", "migrate:fresh")
		}
		down, err := migrate.Down(ctx, a.DB, 1<<30)
		if err != nil {
			return err
		}
		fmt.Println("rolled back", len(down), "migrations")
		up, err := migrate.Up(ctx, a.DB)
		for _, n := range up {
			fmt.Println("migrated  ", n)
		}
		if err != nil || !hasFlag(args, "--seed") {
			return err
		}
		if err := seed.Run(ctx, a.DB); err != nil {
			return err
		}
		fmt.Println("seeded")
		return nil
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
	case "time:utc":
		if err := needDB(); err != nil {
			return err
		}
		return timeUTC(ctx, a.DB, args[1:])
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
		// --open: only what has no login middleware in front
		open := slices.Contains(args[1:], "--open")
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "METHOD\tPATH\tNAME\tLOGIN\tMIDDLEWARE")
		for _, e := range a.Endpoints() {
			if open && e.Login {
				continue
			}
			login := "-"
			if e.Login {
				login = "yes"
			}
			// the middleware every route has says nothing
			var own []string
			for _, m := range e.Middleware {
				if m != "auth.TrackDefault" && strings.HasPrefix(m, "auth.") || strings.HasPrefix(m, "tenant.") || strings.HasPrefix(m, "panel.") {
					own = append(own, m)
				}
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", e.Method, e.Path, e.Name, login, strings.Join(own, ", "))
		}
		return w.Flush()
	case "api:docs":
		prefix, out := "/api", filepath.Join("docs", "openapi.json")
		for _, s := range args[1:] {
			if v, ok := strings.CutPrefix(s, "--prefix="); ok {
				prefix = v
			}
			if v, ok := strings.CutPrefix(s, "--out="); ok {
				out = v
			}
		}
		b, err := api.OpenAPI(a.Router, api.Info{Title: a.Config.Name + " API", Prefix: prefix, Bearer: true})
		if err != nil {
			return err
		}
		// The file stays inside the project folder, whatever --out says.
		if !filepath.IsLocal(out) {
			return fmt.Errorf("api:docs: --out must be a path inside the project, got %q", out)
		}
		root, err := os.OpenRoot(".")
		if err != nil {
			return err
		}
		defer root.Close()
		if err := root.MkdirAll(filepath.Dir(out), 0o750); err != nil {
			return err
		}
		if err := root.WriteFile(out, append(b, '\n'), 0o644); err != nil {
			return err
		}
		fmt.Println("OpenAPI written:", out)
		return nil
	case "queue:work":
		dq, ok := a.Queue.(*queue.Database)
		if !ok {
			return errs.New("ARV-CFG-001", "QUEUE_DRIVER=database")
		}
		fmt.Println("processing jobs, press Ctrl+C to stop")
		return dq.Work(ctx)
	case "queue:failed":
		dq, ok := a.Queue.(*queue.Database)
		if !ok {
			return errs.New("ARV-CFG-001", "QUEUE_DRIVER=database")
		}
		jobs, err := dq.Failed(ctx)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tJOB\tFAILED AT\tERROR")
		for _, j := range jobs {
			fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", j.ID, j.Name, j.FailedAt.Format("2006-01-02 15:04"), firstLine(j.Error, 80))
		}
		return w.Flush()
	case "queue:retry":
		dq, ok := a.Queue.(*queue.Database)
		if !ok {
			return errs.New("ARV-CFG-001", "QUEUE_DRIVER=database")
		}
		var ids []int64
		for _, s := range args[1:] {
			if s == "all" {
				ids = nil
				break
			}
			id, err := strconv.ParseInt(s, 10, 64)
			if err != nil {
				return errs.New("ARV-CLI-001", "queue:retry "+s)
			}
			ids = append(ids, id)
		}
		if len(args) < 2 {
			return errs.New("ARV-CLI-001", "queue:retry needs an id or all")
		}
		n, err := dq.Retry(ctx, ids...)
		if err == nil {
			fmt.Println("back on the queue:", n)
		}
		return err
	case "schedule:list":
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "TASK\tCRON\tNEXT RUN")
		now := time.Now().In(a.Schedule.Location())
		for _, t := range a.Schedule.Tasks() {
			next := "-"
			if n := t.Next(now); !n.IsZero() {
				next = n.Format("2006-01-02 15:04 MST")
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", t.Name, t.Expr(), next)
		}
		return w.Flush()
	case "schedule:run":
		if es := a.Schedule.RunDue(ctx); len(es) > 0 {
			return es[0]
		}
		return nil
	case "model:prune":
		if err := needDB(); err != nil {
			return err
		}
		res, err := database.Prune(ctx, a.DB)
		for t, n := range res {
			fmt.Printf("%s: %d rows removed\n", t, n)
		}
		if err == nil && len(res) == 0 {
			fmt.Println("no model is marked with database.Prunable")
		}
		return err
	case "log:tail":
		return tailLog(ctx, args[1:])
	case "backup:verify":
		if len(args) < 2 {
			return errs.New("ARV-CLI-001", "backup:verify needs a file")
		}
		if err := backup.Verify(args[1]); err != nil {
			return err
		}
		fmt.Println("backup looks complete:", args[1])
		return nil
	case "backup:clean":
		if err := needDB(); err != nil {
			return err
		}
		keep := 14
		for _, s := range args[1:] {
			if v, ok := strings.CutPrefix(s, "--keep="); ok {
				keep, _ = strconv.Atoi(v)
			}
		}
		n, err := backup.Clean("", a.DB.Name, keep)
		if err == nil {
			fmt.Printf("removed %d old backups, kept the newest %d\n", n, keep)
		}
		return err
	case "schedule:work":
		fmt.Println("running scheduled tasks, press Ctrl+C to stop")
		return a.Schedule.Run(ctx)
	case "backup:run":
		if err := needDB(); err != nil {
			return err
		}
		path, err := backup.Run(ctx, a.DB, backup.Options{Keep: 14})
		if err == nil {
			fmt.Println("backup written:", path)
		}
		return err
	case "backup:list":
		if err := needDB(); err != nil {
			return err
		}
		files, err := backup.List("", a.DB.Name)
		for _, f := range files {
			fmt.Println(f)
		}
		return err
	case "backup:restore":
		if err := needDB(); err != nil {
			return err
		}
		if len(args) < 2 {
			return errs.New("ARV-CLI-001", "backup:restore needs a file")
		}
		if err := backup.Restore(ctx, a.DB, args[1], "", backup.Options{}); err != nil {
			return err
		}
		fmt.Println("restored from", args[1])
		return nil
	}
	return errs.New("ARV-CLI-001", args[0])
}

// timeUTC shows, and with --yes does, the one-time move of old local times to
// UTC: time:utc --from=+07:00 [--skip=table,table.column] [--include-zoned].
func timeUTC(ctx context.Context, db *database.DB, args []string) error {
	o := migrate.UTCOptions{}
	from := ""
	for _, s := range args {
		switch {
		case s == "--yes":
			o.Apply = true
		case s == "--include-zoned":
			o.Zoned = true
		case strings.HasPrefix(s, "--from="):
			from = strings.TrimPrefix(s, "--from=")
		case strings.HasPrefix(s, "--skip="):
			o.Skip = append(o.Skip, strings.Split(strings.TrimPrefix(s, "--skip="), ",")...)
		default:
			return errs.New("ARV-CLI-001", "time:utc "+s)
		}
	}
	offset, err := migrate.ParseOffset(from)
	if err != nil {
		return err
	}
	o.Offset = offset
	tables, err := migrate.ConvertToUTC(ctx, db, o)
	if len(tables) > 0 {
		if ferr := printUTC(tables); err == nil {
			err = ferr
		}
	}
	if err != nil {
		if o.Apply {
			fmt.Println("nothing was changed")
		}
		return err
	}
	if !o.Apply {
		fmt.Println("\nNothing was changed. If NEWEST NOW is local time and AFTER is UTC, make a backup")
		fmt.Println("(backup:run), stop the app, then run the same command with --yes. It runs only once.")
		return nil
	}
	fmt.Println("done: the old times are now in UTC")
	return nil
}

func printUTC(tables []migrate.UTCTable) error {
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "TABLE\tROWS\tCOLUMNS\tNEWEST NOW\tAFTER")
	for _, t := range tables {
		if t.Skipped != "" {
			fmt.Fprintf(w, "%s\t-\tskipped: %s\t\t\n", t.Name, t.Skipped)
			continue
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\n", t.Name, t.Rows, strings.Join(t.Columns, ", "), t.Before, t.After)
	}
	return w.Flush()
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func firstLine(s string, max int) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len([]rune(s)) > max {
		s = string([]rune(s)[:max]) + "…"
	}
	return s
}

// tailLog prints the end of the newest daily log and keeps printing new lines
// until Ctrl+C. Flags: -n 50 (lines), --no-follow.
func tailLog(ctx context.Context, args []string) error {
	lines, follow := 50, true
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--no-follow":
			follow = false
		case "-n":
			if i+1 < len(args) {
				lines, _ = strconv.Atoi(args[i+1])
				i++
			}
		}
	}
	file := LatestLog(filepath.Join("storage", "logs"))
	if file == "" {
		return errs.New("ARV-CLI-007")
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	all, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	rows := strings.Split(strings.TrimRight(string(all), "\n"), "\n")
	if len(rows) > lines {
		rows = rows[len(rows)-lines:]
	}
	for _, r := range rows {
		fmt.Println(colorLevel(r))
	}
	if !follow {
		return nil
	}
	rd := bufio.NewReader(f)
	for {
		line, err := rd.ReadString('\n')
		if line != "" {
			fmt.Print(colorLevel(line))
		}
		if err == io.EOF {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(500 * time.Millisecond):
			}
			if latest := LatestLog(filepath.Join("storage", "logs")); latest != file {
				return tailLog(ctx, []string{"-n", "0"}) // a new day started
			}
			continue
		}
		if err != nil {
			return err
		}
	}
}

func colorLevel(s string) string {
	switch {
	case strings.Contains(s, "level=ERROR") || strings.Contains(s, `"level":"ERROR"`):
		return "\033[31m" + s + "\033[0m"
	case strings.Contains(s, "level=WARN") || strings.Contains(s, `"level":"WARN"`):
		return "\033[33m" + s + "\033[0m"
	}
	return s
}
