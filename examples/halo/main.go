// Halo is the smallest ARVES GO app: one page with a layout and a component.
//
//	cd examples/halo
//	go run .
//
// Then open http://localhost:8080.
package main

import (
	"embed"
	"io/fs"
	"time"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/web"
)

//go:embed resources/views
var views embed.FS

//go:embed public
var public embed.FS

func main() {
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

	r := app.Router
	r.Get("/", home).Name("home")
	r.Get("/halo/{name}", greet).Name("greet")
	return app, nil
}

func home(c *web.Context) error {
	return c.View("home", web.Map{
		"Title": "Halo dari ARVES GO",
		"Now":   time.Now(),
		"Price": 125000,
	})
}

func greet(c *web.Context) error {
	name := c.Param("name")
	if c.WantsJSON() {
		return c.JSON(200, web.Map{"message": "Halo, " + name})
	}
	return c.View("greet", web.Map{"Title": "Halo " + name, "Name": name})
}
