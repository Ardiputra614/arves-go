// Package web holds the request context that every handler receives.
package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/validate"
)

// Handler is the shape of every controller action.
//
//	func (ProductController) Show(c *web.Context) error {
//	    return c.View("products/show", web.Map{"Product": p})
//	}
type Handler func(c *Context) error

// Map is a short name for view and JSON data.
type Map = map[string]any

// Context is one request and its response.
type Context struct {
	Request  *http.Request
	Response http.ResponseWriter

	kernel *Kernel
	status int
}

// Logger is the app's logger, or slog's default one outside an app.
func (c *Context) Logger() *slog.Logger {
	if c.kernel != nil && c.kernel.Logger != nil {
		return c.kernel.Logger
	}
	return slog.Default()
}

// NewContext wraps a request. The router does this for you.
func NewContext(k *Kernel, w http.ResponseWriter, r *http.Request) *Context {
	return &Context{Request: r, Response: w, kernel: k}
}

// Context returns the request context, for database calls and timeouts.
func (c *Context) Context() context.Context { return c.Request.Context() }

// Param returns a path value, for example {id} in /products/{id}.
func (c *Context) Param(name string) string {
	return chi.URLParam(c.Request, name)
}

// Query returns a query string value, for example ?page=2.
func (c *Context) Query(name string) string {
	return c.Request.URL.Query().Get(name)
}

// Form returns a form field from a POST, PUT or PATCH body.
func (c *Context) Form(name string) string {
	return c.Request.FormValue(name)
}

// Header returns a request header.
func (c *Context) Header(name string) string { return c.Request.Header.Get(name) }

// SetHeader sets a response header.
func (c *Context) SetHeader(name, value string) { c.Response.Header().Set(name, value) }

// RequestID returns the id given to this request by the RequestID middleware.
func (c *Context) RequestID() string { return RequestIDFrom(c.Request.Context()) }

// IsHTMX reports whether htmx sent the request.
func (c *Context) IsHTMX() bool { return c.Request.Header.Get("HX-Request") == "true" }

// WantsJSON reports whether the client asked for JSON, or the app is an API.
func (c *Context) WantsJSON() bool {
	if c.kernel != nil && c.kernel.API {
		return true
	}
	accept := c.Request.Header.Get("Accept")
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}

// Status sets the status for the next response. View uses 200 by default.
func (c *Context) Status(code int) *Context {
	c.status = code
	return c
}

// View renders a page from resources/views, for example "products/show".
func (c *Context) View(name string, data Map) error {
	if c.kernel == nil || c.kernel.Views == nil {
		return errs.New("ARV-VIEW-005")
	}
	if data == nil {
		data = Map{}
	}
	if _, ok := data["Request"]; !ok {
		data["Request"] = c.Request
	}
	if sess := PeekSession(c.Request.Context()); sess != nil {
		data["_csrf"] = csrfToken{sess}
		data["_old"], _ = sess.Flashed("_old").(map[string]any)
		data["_errors"] = flashedErrors(sess.Flashed("_errors"))
		data["_flash"] = sess.old
	}
	var buf strings.Builder
	if err := c.kernel.Views.Render(&buf, name, data); err != nil {
		return err
	}
	c.Response.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.Response.WriteHeader(c.code(http.StatusOK))
	_, err := io.WriteString(c.Response, buf.String())
	return err
}

// JSON answers with v encoded as JSON.
func (c *Context) JSON(status int, v any) error {
	c.Response.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.Response.WriteHeader(status)
	enc := json.NewEncoder(c.Response)
	enc.SetEscapeHTML(true)
	return enc.Encode(v)
}

// Text answers with plain text.
func (c *Context) Text(status int, s string) error {
	c.Response.Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.Response.WriteHeader(status)
	_, err := io.WriteString(c.Response, s)
	return err
}

// NoContent answers 204 with no body.
func (c *Context) NoContent() error {
	c.Response.WriteHeader(http.StatusNoContent)
	return nil
}

// Redirect sends the browser to a path on this site with 303 See Other.
// Only paths that start with a single "/" are allowed, so a form field cannot
// send users to another site. Use RedirectAway for full URLs you trust.
func (c *Context) Redirect(path string) error {
	if !isLocalPath(path) {
		path = "/"
	}
	if c.IsHTMX() {
		c.Response.Header().Set("HX-Redirect", path)
		c.Response.WriteHeader(http.StatusNoContent)
		return nil
	}
	http.Redirect(c.Response, c.Request, path, http.StatusSeeOther)
	return nil
}

// Back redirects to the page the request came from, when it is on this site,
// or to "/".
func (c *Context) Back() error {
	ref, err := url.Parse(c.Request.Header.Get("Referer"))
	if err != nil || ref.Host != c.Request.Host || ref.Path == "" {
		return c.Redirect("/")
	}
	return c.Redirect(ref.RequestURI())
}

// RedirectAway sends the browser to a full URL that your code chose.
func (c *Context) RedirectAway(u string) error {
	http.Redirect(c.Response, c.Request, u, http.StatusSeeOther)
	return nil
}

// RedirectRoute redirects to a named route.
func (c *Context) RedirectRoute(name string, params ...any) error {
	u, err := c.Route(name, params...)
	if err != nil {
		return err
	}
	return c.Redirect(u)
}

// Route builds the URL of a named route.
func (c *Context) Route(name string, params ...any) (string, error) {
	if c.kernel == nil || c.kernel.URL == nil {
		return "", errs.New("ARV-ROUTE-002", name)
	}
	return c.kernel.URL(name, params...)
}

// StatusCode returns the status set with Status, or 200.
func (c *Context) StatusCode() int { return c.code(http.StatusOK) }

func (c *Context) code(def int) int {
	if c.status != 0 {
		return c.status
	}
	return def
}

// flashedErrors turns flashed validation errors (which went through JSON in
// the cookie) back into a map of field to messages.
func flashedErrors(v any) map[string][]string {
	out := map[string][]string{}
	switch e := v.(type) {
	case validate.Errors:
		return e
	case map[string]any:
		for k, list := range e {
			if items, ok := list.([]any); ok {
				for _, it := range items {
					out[k] = append(out[k], fmt.Sprint(it))
				}
			}
		}
	}
	return out
}

// IsLocalPath reports whether p is a path on this site that is safe to
// redirect to: it starts with one "/" and has no host, so "//evil.test" and
// "/\\evil.test" (which browsers treat as another site) are refused.
func IsLocalPath(p string) bool { return isLocalPath(p) }

func isLocalPath(p string) bool {
	if p == "" || p[0] != '/' || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") {
		return false
	}
	u, err := url.Parse(p)
	return err == nil && u.Host == "" && u.Scheme == ""
}

type closingKey struct{}

// WithClosing marks ctx with a channel that is closed when the server starts
// to shut down. foundation sets it on every request.
func WithClosing(ctx context.Context, ch <-chan struct{}) context.Context {
	return context.WithValue(ctx, closingKey{}, ch)
}

// Closing returns a channel that is closed when the server starts to shut
// down, so long-lived handlers such as streams can end early. Without a
// server that sets it, the channel never closes.
func Closing(ctx context.Context) <-chan struct{} {
	ch, _ := ctx.Value(closingKey{}).(<-chan struct{})
	return ch
}
