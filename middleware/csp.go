package middleware

import (
	"net/http"
	"slices"
	"strings"
)

// AllowCSP lets the pages of one group load more than the rest of the site.
// Each rule adds sources to one directive of the Content-Security-Policy:
//
//	g.Use(middleware.AllowCSP("img-src https:", "frame-src https://www.youtube.com"))
//
// A directive the policy does not have yet starts from its default-src, so
// what worked before keeps working.
func AllowCSP(rules ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			if csp := h.Get("Content-Security-Policy"); csp != "" {
				h.Set("Content-Security-Policy", addCSP(csp, rules))
			}
			next.ServeHTTP(w, r)
		})
	}
}

func addCSP(csp string, rules []string) string {
	var names []string
	sources := map[string][]string{}
	for _, d := range strings.Split(csp, ";") {
		if f := strings.Fields(d); len(f) > 0 && !slices.Contains(names, f[0]) { // browsers use the first one
			names = append(names, f[0])
			sources[f[0]] = f[1:]
		}
	}
	for _, rule := range rules {
		f := strings.Fields(strings.ReplaceAll(rule, ";", " "))
		if len(f) < 2 {
			continue
		}
		name := f[0]
		if !slices.Contains(names, name) {
			names = append(names, name)
			sources[name] = slices.Clone(sources["default-src"])
		}
		for _, s := range f[1:] {
			if !slices.Contains(sources[name], s) {
				sources[name] = append(sources[name], s)
			}
		}
		if len(sources[name]) > 1 {
			sources[name] = slices.DeleteFunc(sources[name], func(s string) bool { return s == "'none'" })
		}
	}
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = strings.Join(append([]string{n}, sources[n]...), " ")
	}
	return strings.Join(parts, "; ")
}
