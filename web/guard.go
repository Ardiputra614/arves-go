package web

import (
	"context"
	"net/http"
)

type guardKey struct{}

// Guard adds a check that runs right before the handler, after every
// middleware. Use it in a middleware that can only decide once later
// middleware has run: auth.Bearer checks the tenant of a token this way,
// because tenant.Middleware usually runs after it. An error stops the request.
func Guard(r *http.Request, check func(ctx context.Context) error) *http.Request {
	old, _ := r.Context().Value(guardKey{}).([]func(context.Context) error)
	list := append(append([]func(context.Context) error{}, old...), check)
	return r.WithContext(context.WithValue(r.Context(), guardKey{}, list))
}

// CheckGuards runs the checks added with Guard. The router does this for every
// route and mounted handler; a plain http.Handler outside the router calls it
// itself.
func CheckGuards(ctx context.Context) error {
	list, _ := ctx.Value(guardKey{}).([]func(context.Context) error)
	for _, check := range list {
		if err := check(ctx); err != nil {
			return err
		}
	}
	return nil
}
