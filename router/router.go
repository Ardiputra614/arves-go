// Package router maps URLs to handlers. It wraps chi and adds named routes,
// so links are built from names instead of typed by hand.
//
//	r.Get("/products/{id}", products.Show).Name("products.show")
//	url, _ := r.URL("products.show", 12) // "/products/12"
package router

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/web"
)

// Router registers routes. Groups share the same registry of names.
type Router struct {
	mux    chi.Router
	kernel *web.Kernel
	prefix string // full prefix, for names and the route list
	join   string // the part of prefix that mux does not know about, see Group
	groups map[string]bool
	reg    *registry
}

type registry struct {
	mu    sync.RWMutex
	names map[string]string // name -> full pattern
	where map[string]string // name -> file:line of first use
	errs  []error
	all   []*RouteInfo // every route in the order added, for route:list and api:docs
}

// RouteInfo describes one route. Summary, Input and Outputs are optional
// notes for the OpenAPI document (`arves api:docs`).
type RouteInfo struct {
	Method  string
	Pattern string
	Name    string
	Summary string
	Input   any         // a value of the request body type, for example requests.StoreProduct{}
	Outputs map[int]any // status -> a value of the response type
}

// Route is one registered route. Call Name to give it a name.
type Route struct {
	r       *Router
	pattern string
	file    string
	line    int
	info    *RouteInfo
}

// New makes a router that runs handlers through kernel.
func New(kernel *web.Kernel) *Router {
	r := &Router{
		mux:    chi.NewRouter(),
		kernel: kernel,
		groups: map[string]bool{},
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
	r.mux.Head(r.path(pattern), r.kernel.Serve(h))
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
//
// The same prefix may be used by several groups, such as the login page and
// the admin panel both under "/admin". Each has only its own middleware.
func (r *Router) Group(prefix string, fn func(g *Router)) {
	if prefix == "/" {
		prefix = ""
	}
	if prefix == "" || r.groups[r.join+prefix] {
		// chi mounts a prefix once, so a second group adds its routes with
		// their full path. chi prefers those to the mounted prefix.
		r.mux.Group(func(sub chi.Router) {
			fn(&Router{mux: sub, kernel: r.kernel, prefix: r.prefix + prefix, join: r.join + prefix, groups: r.groups, reg: r.reg})
		})
		return
	}
	r.groups[r.join+prefix] = true
	r.mux.Route(r.path(prefix), func(sub chi.Router) {
		fn(&Router{mux: sub, kernel: r.kernel, prefix: r.prefix + prefix, groups: map[string]bool{}, reg: r.reg})
	})
}

// path is a pattern as mux must know it.
func (r *Router) path(pattern string) string {
	if r.join != "" && pattern == "/" {
		return r.join
	}
	return r.join + pattern
}

// Sibling makes a router with its own URLs that shares names and the route
// list with r. foundation uses it for App.Stateless.
func (r *Router) Sibling() *Router {
	return &Router{mux: chi.NewRouter(), kernel: r.kernel, groups: map[string]bool{}, reg: r.reg}
}

// Match reports whether a route answers this method and path.
func (r *Router) Match(method, path string) bool {
	return r.mux.Match(chi.NewRouteContext(), method, path)
}

// File serves one file of fsys at an exact path, for files that must sit at
// the root of the site: r.File("/favicon.ico", public, "favicon.ico").
func (r *Router) File(pattern string, fsys fs.FS, name string) *Route {
	return r.Get(pattern, func(c *web.Context) error {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return errs.New("ARV-ROUTE-404", c.Request.URL.Path)
		}
		c.Response.Header().Set("Cache-Control", "public, max-age=86400")
		http.ServeContent(c.Response, c.Request, name, time.Time{}, bytes.NewReader(b))
		return nil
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
	r.mux.Get(r.path(prefix+"/*"), serve)
	r.mux.Head(r.path(prefix+"/*"), serve)
}

// Mount attaches any http.Handler under a prefix. Checks added with web.Guard
// run before it, as they do for routes.
func (r *Router) Mount(prefix string, h http.Handler) {
	r.mux.Mount(r.path(prefix), http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if err := web.CheckGuards(req.Context()); err != nil {
			r.kernel.HandleError(web.NewContext(r.kernel, w, req), err)
			return
		}
		h.ServeHTTP(w, req)
	}))
}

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
	r.mux.Method(method, r.path(pattern), r.kernel.Serve(h))
	info := &RouteInfo{Method: method, Pattern: r.prefix + pattern}
	r.reg.mu.Lock()
	r.reg.all = append(r.reg.all, info)
	r.reg.mu.Unlock()
	return &Route{r: r, pattern: r.prefix + pattern, file: web.ShortPath(file), line: line, info: info}
}

// Describe sets a one-line summary for the API document.
func (rt *Route) Describe(summary string) *Route { rt.info.Summary = summary; return rt }

// Accepts names the request body type for the API document; validate tags
// become its rules: r.Post(...).Accepts(requests.StoreProduct{}).
func (rt *Route) Accepts(body any) *Route { rt.info.Input = body; return rt }

// Returns names a response type for a status: .Returns(201, resources.Product{}).
func (rt *Route) Returns(status int, body any) *Route {
	if rt.info.Outputs == nil {
		rt.info.Outputs = map[int]any{}
	}
	rt.info.Outputs[status] = body
	return rt
}

// Routes lists every route in the order it was added.
func (r *Router) Routes() []RouteInfo {
	r.reg.mu.RLock()
	defer r.reg.mu.RUnlock()
	out := make([]RouteInfo, len(r.reg.all))
	for i, ri := range r.reg.all {
		out[i] = *ri
	}
	return out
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
	rt.info.Name = name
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
