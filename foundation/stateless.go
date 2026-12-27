package foundation

import (
	"net/http"

	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/router"
)

// StatelessOptions changes Stateless.
type StatelessOptions struct {
	// Only limits these routes to requests it accepts; other requests go on
	// to the ordinary routes. web.NoSession is handy for an API that both
	// other servers and your own pages call at the same URL.
	Only func(r *http.Request) bool
	// InMaintenance keeps the routes working during `arves down`, so a
	// payment notice that comes in is not lost.
	InMaintenance bool
}

type stateless struct {
	r *router.Router
	o StatelessOptions
	h http.Handler
}

// Endpoints lists everything the app answers, the Stateless routes included.
// `arves route:list` prints it.
func (a *App) Endpoints() []router.Endpoint {
	out := a.Router.Endpoints()
	for _, s := range a.stateless {
		out = append(out, s.r.Endpoints()...)
	}
	return out
}

// Stateless registers routes without session and without the CSRF check, for
// webhooks and public APIs that other servers call:
//
//	app.Stateless(foundation.StatelessOptions{InMaintenance: true}, func(g *router.Router) {
//	    g.Post("/webhook/payment", hooks.Payment).Name("webhook.payment")
//	})
//
// Such a route never knows who is logged in in the browser, so another site
// cannot use a visitor's login through it. Check who is calling yourself: a
// signature for webhooks, auth.Bearer for an API. Logging, security headers,
// the body limit and the visitor's real IP work as on other routes.
func (a *App) Stateless(o StatelessOptions, fn func(g *router.Router)) {
	r := a.Router.Sibling()
	fn(r)
	h := http.Handler(r)
	if a.cors != nil {
		h = a.cors(h)
	}
	if !o.InMaintenance {
		h = middleware.Maintenance(MaintenanceFile)(h)
	}
	a.stateless = append(a.stateless, stateless{r: r, o: o, h: h})
}

func (a *App) serveStateless(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, s := range a.stateless {
			if (s.o.Only == nil || s.o.Only(r)) && s.r.Match(r.Method, r.URL.Path) {
				s.h.ServeHTTP(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
