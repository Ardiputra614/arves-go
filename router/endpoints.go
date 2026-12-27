package router

import (
	"net/http"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Endpoint is something the app answers: a method and a path, with the
// middleware in front of it.
type Endpoint struct {
	Method     string // "*" for a mounted handler that takes every method
	Path       string
	Name       string
	Middleware []string // such as "auth.Required"
	// Login is true when a middleware of package auth that refuses visitors
	// who are not logged in stands in front. A check written inside a handler,
	// or in your own middleware, is not seen.
	Login bool
}

var (
	loginMiddleware = []string{"auth.Required", "auth.Active", "auth.RequireScopes", "auth.ResourceScopes"}
	closureSuffix   = regexp.MustCompile(`(\.func\d+|\.\d+|-fm)+$`)
)

// Endpoints lists everything this router answers, also what Static and Mount
// added, which Routes does not know. Use it to find endpoints nobody
// remembers and routes left open (`arves route:list --open`).
func (r *Router) Endpoints() []Endpoint {
	names := map[string]string{}
	for _, rt := range r.Routes() {
		names[rt.Method+" "+rt.Pattern] = rt.Name
	}
	var out []Endpoint
	byPath := map[string][]int{}
	chi.Walk(r.mux, func(method, path string, _ http.Handler, mws ...func(http.Handler) http.Handler) error {
		e := Endpoint{Method: method, Path: path, Name: names[method+" "+path]}
		for _, mw := range mws {
			name := ""
			if f := runtime.FuncForPC(reflect.ValueOf(mw).Pointer()); f != nil {
				name = f.Name()
			}
			name = closureSuffix.ReplaceAllString(name[strings.LastIndex(name, "/")+1:], "")
			e.Middleware = append(e.Middleware, name)
			e.Login = e.Login || slices.Contains(loginMiddleware, name)
		}
		byPath[path] = append(byPath[path], len(out))
		out = append(out, e)
		return nil
	})
	// One line for a handler that takes every method, and no HEAD next to GET.
	drop := map[int]bool{}
	for _, at := range byPath {
		get := slices.ContainsFunc(at, func(i int) bool { return out[i].Method == http.MethodGet })
		for n, i := range at {
			switch {
			case len(at) >= 8 && n > 0:
				drop[i] = true
			case len(at) >= 8:
				out[i].Method = "*"
			case get && out[i].Method == http.MethodHead:
				drop[i] = true
			}
		}
	}
	kept := out[:0]
	for i, e := range out {
		if !drop[i] {
			kept = append(kept, e)
		}
	}
	slices.SortFunc(kept, func(a, b Endpoint) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return strings.Compare(a.Method, b.Method)
	})
	return kept
}
