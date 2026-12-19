// Package api helps with JSON APIs: resources that choose which fields go
// out, versions that announce their end, and an OpenAPI document built from
// your routes (`arves api:docs`).
package api

import (
	"net/http"
	"strconv"
	"time"
)

// Map turns rows into their JSON shape, so secret columns never leave by
// accident:
//
//	return c.JSON(200, api.Map(products, resources.Product))
func Map[T, R any](rows []T, fn func(T) R) []R {
	out := make([]R, len(rows))
	for i, r := range rows {
		out[i] = fn(r)
	}
	return out
}

// Page is a list with a cursor for the next page (0 when there is none).
type Page[R any] struct {
	Data []R   `json:"data"`
	Next int64 `json:"next,omitempty"`
}

// NewPage maps rows and adds the cursor from CursorPaginate.
func NewPage[T, R any](rows []T, next int64, fn func(T) R) Page[R] {
	return Page[R]{Data: Map(rows, fn), Next: next}
}

// Deprecated marks a group of routes, such as /api/v1, as on its way out.
// Every answer gets the Deprecation header with the date it was deprecated
// (RFC 9745), the Sunset date when it stops working (RFC 8594) and, when
// given, a Link to the version that replaces it.
//
//	r.Group("/api/v1", func(g *router.Router) {
//	    g.Use(api.Deprecated(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
//	        time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC), "/api/v2"))
//	})
func Deprecated(since, sunset time.Time, successor string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Deprecation", "@"+strconv.FormatInt(since.Unix(), 10))
			if !sunset.IsZero() {
				h.Set("Sunset", sunset.UTC().Format(http.TimeFormat))
			}
			if successor != "" {
				h.Add("Link", "<"+successor+`>; rel="successor-version"`)
			}
			next.ServeHTTP(w, r)
		})
	}
}
