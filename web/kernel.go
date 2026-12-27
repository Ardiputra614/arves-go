package web

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"runtime"
	"strings"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/validate"
)

// Renderer draws a named view. The view package provides one.
type Renderer interface {
	Render(w io.Writer, name string, data any) error
}

// Kernel is what the router needs to run handlers. foundation.New fills it in.
type Kernel struct {
	Views  Renderer
	Debug  bool
	API    bool
	Logger *slog.Logger
	URL    func(name string, params ...any) (string, error)
	// ErrorPage, when set, renders error pages for browsers in production.
	ErrorPage func(c *Context, status int, message string) error
}

// Serve turns a Handler into an http.HandlerFunc, with panic recovery and
// error pages in the three-line format.
func (k *Kernel) Serve(h Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c := NewContext(k, w, r)
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p)
				}
				file, line := panicPlace()
				err := errs.New("ARV-HTTP-500", fmt.Sprint(p)).At(file, line)
				k.HandleError(c, err)
			}
		}()
		if err := CheckGuards(r.Context()); err != nil {
			k.HandleError(c, err)
			return
		}
		if err := h(c); err != nil {
			k.HandleError(c, err)
		}
	}
}

// HandleError answers the request with err, as JSON or as a page.
func (k *Kernel) HandleError(c *Context, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	var verrs validate.Errors
	if errors.As(err, &verrs) {
		k.validationFailed(c, verrs)
		return
	}
	status := http.StatusInternalServerError
	code := ""
	var httpErr *HTTPError
	e, isArv := errs.As(err)
	switch {
	case errors.As(err, &httpErr):
		status = httpErr.Status
	case isArv:
		status = e.HTTPStatus()
		code = e.Code
	}
	if status >= 500 && k.Logger != nil {
		attrs := []any{"request_id", c.RequestID(), "method", c.Request.Method, "path", c.Request.URL.Path}
		if isArv && e.Err != nil {
			attrs = append(attrs, "cause", e.Err.Error())
		}
		k.Logger.Error(strings.ReplaceAll(err.Error(), "\n", " | "), attrs...)
	}
	public := publicMessage(status, err, httpErr, e)
	detail := ""
	if k.Debug {
		detail = err.Error()
	}
	if c.WantsJSON() {
		body := Map{
			"type":   "about:blank",
			"title":  http.StatusText(status),
			"status": status,
			"detail": public,
		}
		if code != "" {
			body["code"] = code
		}
		if detail != "" {
			body["debug"] = strings.Split(detail, "\n")
		}
		if id := c.RequestID(); id != "" {
			body["request_id"] = id
		}
		c.Response.Header().Set("Content-Type", "application/problem+json")
		c.Response.WriteHeader(status)
		_ = encodeJSON(c.Response, body)
		return
	}
	if !k.Debug && k.ErrorPage != nil {
		if k.ErrorPage(c, status, public) == nil {
			return
		}
	}
	c.Response.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.Response.WriteHeader(status)
	body := detail
	if body == "" {
		body = public
	}
	fmt.Fprintf(c.Response, errorPage, status, html.EscapeString(http.StatusText(status)),
		html.EscapeString(body), html.EscapeString(c.RequestID()))
}

// validationFailed sends JSON clients a 422 with the errors, and sends
// browsers back to the form with the errors and their input flashed.
func (k *Kernel) validationFailed(c *Context, e validate.Errors) {
	if c.WantsJSON() {
		c.Response.Header().Set("Content-Type", "application/problem+json")
		c.Response.WriteHeader(http.StatusUnprocessableEntity)
		_ = encodeJSON(c.Response, Map{
			"type": "about:blank", "title": "Unprocessable Entity", "status": 422,
			"detail": "the given data was invalid", "errors": e, "request_id": c.RequestID(),
		})
		return
	}
	if s := PeekSession(c.Request.Context()); s != nil {
		old := map[string]any{}
		for key, v := range c.Request.PostForm {
			if len(v) > 0 && !strings.Contains(strings.ToLower(key), "password") && key != "_token" {
				old[key] = v[0]
			}
		}
		s.Flash("_errors", e)
		s.Flash("_old", old)
		_ = c.Back()
		return
	}
	c.Response.Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.Response.WriteHeader(http.StatusUnprocessableEntity)
	fmt.Fprintln(c.Response, e.Error())
}

func publicMessage(status int, err error, httpErr *HTTPError, e *errs.Error) string {
	if httpErr != nil && httpErr.Message != "" {
		return httpErr.Message
	}
	if e != nil && status < 500 {
		return e.Message()
	}
	return http.StatusText(status)
}

// HTTPError stops a handler with a status, for example web.Abort(404, "").
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%d %s", e.Status, e.Message)
	}
	return fmt.Sprintf("%d %s", e.Status, http.StatusText(e.Status))
}

// Abort returns an error that answers with status and a message for the user.
func Abort(status int, message string) error {
	return &HTTPError{Status: status, Message: message}
}

// panicPlace finds the first frame outside the runtime and this package.
func panicPlace() (string, int) {
	pcs := make([]uintptr, 32)
	n := runtime.Callers(3, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		if !strings.HasPrefix(f.Function, "runtime.") &&
			!strings.Contains(f.Function, "arves-go/web.") {
			return ShortPath(f.File), f.Line
		}
		if !more {
			return "", 0
		}
	}
}

// ShortPath trims a source path to the part a user recognises,
// for example app/controllers/home.go.
func ShortPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	for _, dir := range []string{"/app/", "/routes/", "/config/", "/resources/", "/database/", "/examples/", "/cmd/"} {
		if i := strings.LastIndex(p, dir); i >= 0 {
			return p[i+1:]
		}
	}
	if i := strings.LastIndex(p, "/"); i >= 0 {
		if j := strings.LastIndex(p[:i], "/"); j >= 0 {
			return p[j+1:]
		}
	}
	return p
}

const errorPage = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>%[1]d %[2]s</title>
<style>body{font:16px/1.5 system-ui,sans-serif;margin:0;padding:2rem;background:#f8fafc;color:#0f172a}
main{max-width:56rem;margin:auto}h1{font-size:1.25rem}pre{white-space:pre-wrap;background:#0f172a;color:#e2e8f0;padding:1rem;border-radius:.5rem;font-size:.9rem}
small{color:#64748b}</style></head>
<body><main><h1>%[1]d %[2]s</h1><pre>%[3]s</pre><small>%[4]s</small></main></body></html>`
