// Package arvestest makes testing ARVES GO apps short:
//
//	func TestCreateProduct(t *testing.T) {
//	    c := arvestest.New(t, app.Handler())
//	    c.Get("/products/create").AssertOK().AssertSee("Tambah produk")
//	    c.Post("/products", arvestest.Form{"name": "Kopi", "price": "18000"}).
//	        AssertRedirect("/products")
//	    c.Get("/products").AssertSee("Kopi")
//	}
//
// Post reads the CSRF token from the last page automatically.
package arvestest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/web"
)

// Form is form data for Post.
type Form map[string]string

// Client sends requests to an app in memory and keeps cookies like a browser.
type Client struct {
	t     testing.TB
	h     http.Handler
	jar   *cookiejar.Jar
	token string
	// Headers are sent with every request, for example Authorization.
	Headers map[string]string
}

// New makes a client for handler.
func New(t testing.TB, h http.Handler) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{t: t, h: h, jar: jar, Headers: map[string]string{}}
}

var base, _ = url.Parse("http://arves.test/")
var tokenRe = regexp.MustCompile(`name="_token" value="([^"]+)"|name="csrf-token" content="([^"]+)"`)

// Do sends any request.
func (c *Client) Do(req *http.Request) *Response {
	c.t.Helper()
	req.URL = base.ResolveReference(req.URL)
	req.Host = base.Host
	for _, ck := range c.jar.Cookies(base) {
		req.AddCookie(ck)
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	res := w.Result()
	c.jar.SetCookies(base, res.Cookies())
	body, _ := io.ReadAll(res.Body)
	if m := tokenRe.FindSubmatch(body); m != nil {
		c.token = string(m[1]) + string(m[2])
	}
	return &Response{t: c.t, Code: res.StatusCode, Header: res.Header, Body: string(body)}
}

// Get sends a GET.
func (c *Client) Get(path string) *Response {
	c.t.Helper()
	return c.Do(httptest.NewRequest("GET", path, nil))
}

// Post sends a form with the CSRF token. When no page was loaded yet, it
// loads "/" first to get one.
func (c *Client) Post(path string, f Form) *Response { c.t.Helper(); return c.send("POST", path, f) }

// Put sends a form as PUT.
func (c *Client) Put(path string, f Form) *Response { c.t.Helper(); return c.send("PUT", path, f) }

// Delete sends a DELETE with the CSRF token.
func (c *Client) Delete(path string) *Response { c.t.Helper(); return c.send("DELETE", path, nil) }

func (c *Client) send(method, path string, f Form) *Response {
	c.t.Helper()
	if c.token == "" {
		c.loadToken()
	}
	v := url.Values{}
	for k, val := range f {
		v.Set(k, val)
	}
	if _, ok := f["_token"]; !ok && c.token != "" {
		v.Set("_token", c.token)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", base.ResolveReference(&url.URL{Path: path}).String())
	return c.Do(req)
}

// loadToken opens "/" to get a session and its CSRF token, also when that
// page is a public one that carries neither.
func (c *Client) loadToken() {
	c.t.Helper()
	probed := ""
	req := httptest.NewRequest("GET", "/", nil)
	c.Do(req.WithContext(web.WithTokenProbe(req.Context(), func(t string) { probed = t })))
	if c.token == "" {
		c.token = probed
	}
}

// JSON sends a JSON body and asks for JSON back.
func (c *Client) JSON(method, path string, body any) *Response {
	c.t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("X-CSRF-Token", c.token)
	}
	return c.Do(req)
}

// Response is what the app answered, with assertions that fail the test.
type Response struct {
	t      testing.TB
	Code   int
	Header http.Header
	Body   string
}

// AssertStatus checks the status code.
func (r *Response) AssertStatus(code int) *Response {
	r.t.Helper()
	if r.Code != code {
		r.t.Fatalf("status = %d, want %d\n%s", r.Code, code, clip(r.Body))
	}
	return r
}

// AssertOK checks for 200.
func (r *Response) AssertOK() *Response { r.t.Helper(); return r.AssertStatus(200) }

// AssertSee checks the body contains every text.
func (r *Response) AssertSee(texts ...string) *Response {
	r.t.Helper()
	for _, s := range texts {
		if !strings.Contains(r.Body, s) {
			r.t.Fatalf("body does not contain %q\n%s", s, clip(r.Body))
		}
	}
	return r
}

// AssertDontSee checks the body contains none of texts.
func (r *Response) AssertDontSee(texts ...string) *Response {
	r.t.Helper()
	for _, s := range texts {
		if strings.Contains(r.Body, s) {
			r.t.Fatalf("body contains %q", s)
		}
	}
	return r
}

// AssertRedirect checks for a redirect to path.
func (r *Response) AssertRedirect(path string) *Response {
	r.t.Helper()
	if r.Code < 300 || r.Code > 399 {
		r.t.Fatalf("status = %d, want a redirect\n%s", r.Code, clip(r.Body))
	}
	if loc := r.Header.Get("Location"); loc != path {
		r.t.Fatalf("redirect to %q, want %q", loc, path)
	}
	return r
}

// AssertJSON decodes the body into v.
func (r *Response) AssertJSON(v any) *Response {
	r.t.Helper()
	if err := json.Unmarshal([]byte(r.Body), v); err != nil {
		r.t.Fatalf("body is not JSON: %v\n%s", err, clip(r.Body))
	}
	return r
}

func clip(s string) string {
	if len(s) > 600 {
		return s[:600] + "…"
	}
	return s
}

// RefreshDatabase runs every migration before the test and undoes them after,
// so each test starts with empty tables.
func RefreshDatabase(t testing.TB, db *database.DB) {
	t.Helper()
	ctx := context.Background()
	migrate.Down(ctx, db, 1000)
	if _, err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { migrate.Down(ctx, db, 1000) })
}
