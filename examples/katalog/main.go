// Katalog is a real example built with ARVES GO: a product catalog with
// public SEO-friendly pages, search, an admin panel, a JSON API with bulk
// insert, realtime updates and backups.
//
//	cd examples/katalog
//	go run . migrate && go run . db:seed
//	go run .            # http://localhost:8080, admin at /admin
package main

import (
	"embed"
	"io/fs"
	"os"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/foundation"
)

//go:embed resources/views
var views embed.FS

//go:embed public
var public embed.FS

func main() {
	if os.Getenv("DB_CONNECTION") == "" {
		os.Setenv("DB_CONNECTION", "sqlite")
		os.Setenv("DB_DSN", "file:katalog.db?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)")
	}
	app, err := newApp()
	if err != nil {
		errs.Exit(err)
	}
	errs.Exit(app.Start())
}

func newApp() (*foundation.App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	viewFS, _ := fs.Sub(views, "resources/views")
	publicFS, _ := fs.Sub(public, "public")
	app, err := foundation.New(cfg, foundation.Options{Views: viewFS, Public: publicFS})
	if err != nil {
		return nil, err
	}
	routes(app)
	adminPanel(app)
	schedule(app)
	return app, nil
}

func getenv(k string) string { return os.Getenv(k) }
