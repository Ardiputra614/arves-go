// Package router maps URLs to handlers. It wraps chi and adds named routes,
// so links are built from names instead of typed by hand.
//
//	r.Get("/products/{id}", products.Show).Name("products.show")
//	url, _ := r.URL("products.show", 12) // "/products/12"
package router

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/web"
)

// Router registers routes. Groups share the same registry of names.
type Router struct {
	mux    chi.Router
	kernel *web.Kernel
	prefix string
	reg    *registry
}

type registry struct {
	mu    sync.RWMutex
	names map[string]string // name -> full pattern
	where map[string]string // name -> file:line of first use
	errs  []error
}

// Route is one registered route. Call Name to give it a name.
type Route struct {
	r       *Router
	pattern string
	file    string
	line    int
}

// New makes a router that runs handlers through kernel.
func New(kernel *web.Kernel) *Router {
	r := &Router{
		mux:    chi.NewRouter(),
		kernel: kernel,
		reg:    &registry{names: map[string]string{}, where: map[string]string{}},
	}
	kernel.URL = r.URL
	r.mux.NotFound(kernel.Serve(func(c *web.Context) error {
		return errs.New("ARV-ROUTE-404", c.Request.URL.Path)
	}))
	r.mux.MethodNotAllowed(kernel.Serve(func(c *web.Context) error {
		return errs.New("ARV-ROUTE-405", c.Request.Method, c.Request.URL.Path)
	}))
	return r
}

// Use adds middleware to every route registered after it.
func (r *Router) Use(mw ...func(http.Handler) http.Handler) { r.mux.Use(mw...) }

// Get registers a GET route. HEAD is answered by the same handler.
func (r *Router) Get(pattern string, h web.Handler) *Route {
	rt := r.add("GET", pattern, h)
	r.mux.Head(pattern, r.kernel.Serve(h))
	return rt
}

// Post registers a POST route.
func (r *Router) Post(pattern string, h web.Handler) *Route { return r.add("POST", pattern, h) }

// Put registers a PUT route.
func (r *Router) Put(pattern string, h web.Handler) *Route { return r.add("PUT", pattern, h) }

// Patch registers a PATCH route.
func (r *Router) Patch(pattern string, h web.Handler) *Route { return r.add("PATCH", pattern, h) }

// Delete registers a DELETE route.
func (r *Router) Delete(pattern string, h web.Handler) *Route { return r.add("DELETE", pattern, h) }

// Group registers routes under a prefix, for example "/admin".
// Middleware added inside the group only applies to the group.
// Use "" to share middleware without a prefix.
func (r *Router) Group(prefix string, fn func(g *Router)) {
	if prefix == "" || prefix == "/" {
		r.mux.Group(func(sub chi.Router) {
			fn(&Router{mux: sub, kernel: r.kernel, prefix: r.prefix, reg: r.reg})
		})
		return
	}
	r.mux.Route(prefix, func(sub chi.Router) {
		fn(&Router{mux: sub, kernel: r.kernel, prefix: r.prefix + prefix, reg: r.reg})
	})
}

// Static serves files from fsys under prefix, for example "/assets".
func (r *Router) Static(prefix string, fsys fs.FS) {
	prefix = strings.TrimSuffix(prefix, "/")
	fileServer := http.StripPrefix(r.prefix+prefix, http.FileServer(http.FS(fsys)))
	serve := func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/") {
			http.NotFound(w, req) // no directory listings
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		fileServer.ServeHTTP(w, req)
	}
	r.mux.Get(prefix+"/*", serve)
	r.mux.Head(prefix+"/*", serve)
}

// Mount attaches any http.Handler under a prefix.
func (r *Router) Mount(prefix string, h http.Handler) { r.mux.Mount(prefix, h) }

// ServeHTTP lets the router be used as an http.Handler.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) { r.mux.ServeHTTP(w, req) }

// Err returns the first routing mistake found while registering, such as a
// name used twice. foundation stops the app at start when it is not nil.
func (r *Router) Err() error {
	r.reg.mu.RLock()
	defer r.reg.mu.RUnlock()
	if len(r.reg.errs) == 0 {
		return nil
	}
	return r.reg.errs[0]
}

func (r *Router) add(method, pattern string, h web.Handler) *Route {
	_, file, line, _ := runtime.Caller(2)
	r.mux.Method(method, pattern, r.kernel.Serve(h))
	return &Route{r: r, pattern: r.prefix + pattern, file: web.ShortPath(file), line: line}
}

// Name gives the route a name, for links: c.Route("products.show", id).
func (rt *Route) Name(name string) *Route {
	reg := rt.r.reg
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if first, ok := reg.where[name]; ok {
		reg.errs = append(reg.errs, errs.New("ARV-ROUTE-001", name, first).At(rt.file, rt.line))
		return rt
	}
	reg.names[name] = rt.pattern
	reg.where[name] = fmt.Sprintf("%s:%d", rt.file, rt.line)
	return rt
}

var param = regexp.MustCompile(`\{[^}]+\}`)

// URL builds the path of a named route, filling {params} in order.
// Values are escaped, so user input cannot break the path.
func (r *Router) URL(name string, params ...any) (string, error) {
	r.reg.mu.RLock()
	pattern, ok := r.reg.names[name]
	r.reg.mu.RUnlock()
	if !ok {
		return "", errs.New("ARV-ROUTE-002", name)
	}
	pattern = strings.TrimSuffix(pattern, "/*")
	want := len(param.FindAllString(pattern, -1))
	if want != len(params) {
		return "", errs.New("ARV-ROUTE-003", name, want, len(params))
	}
	i := 0
	out := param.ReplaceAllStringFunc(pattern, func(string) string {
		v := url.PathEscape(fmt.Sprint(params[i]))
		i++
		return v
	})
	if out == "" {
		out = "/"
	}
	return out, nil
}

// Names lists every named route and its pattern, for `arves route:list`.
func (r *Router) Names() map[string]string {
	r.reg.mu.RLock()
	defer r.reg.mu.RUnlock()
	out := make(map[string]string, len(r.reg.names))
	for k, v := range r.reg.names {
		out[k] = v
	}
	return out
}
