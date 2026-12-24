package foundation

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/web"
)

func TestStatelessRoutes(t *testing.T) {
	t.Chdir(t.TempDir())
	a := newApp(t, cfg(), Options{})
	a.Router.Post("/form", func(c *web.Context) error { return c.Text(200, "form") })
	a.Router.Post("/api/order", func(c *web.Context) error { return c.Text(200, "page") })
	a.Stateless(StatelessOptions{InMaintenance: true}, func(g *router.Router) {
		g.Post("/webhook/{name}", func(c *web.Context) error { return c.Text(200, "hook "+c.Param("name")) }).Name("hook")
	})
	a.Stateless(StatelessOptions{Only: web.NoSession}, func(g *router.Router) {
		g.Post("/api/order", func(c *web.Context) error { return c.Text(200, "api") })
	})
	post := func(path, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, nil)
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w
	}
	w := post("/webhook/tripay", "")
	if w.Code != 200 || w.Body.String() != "hook tripay" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Set-Cookie") != "" {
		t.Fatal("webhook:", w.Code, w.Body, w.Header())
	}
	if w := post("/form", ""); w.Code == 200 {
		t.Fatal("an ordinary form must keep its CSRF check")
	}
	if w := post("/api/order", ""); w.Body.String() != "api" {
		t.Fatal("api without cookie:", w.Code, w.Body)
	}
	if w := post("/api/order", web.SessionCookie+"=x"); w.Code == 200 {
		t.Fatal("a browser with a session must pass the CSRF check")
	}
	if u, err := a.Router.URL("hook", "x"); err != nil || u != "/webhook/x" {
		t.Fatal("route name:", u, err)
	}

	if err := os.MkdirAll(filepath.Dir(MaintenanceFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(MaintenanceFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond) // the file is looked at once a second
	if w := post("/webhook/tripay", ""); w.Code != 200 {
		t.Fatal("webhook in maintenance:", w.Code)
	}
	if w := post("/api/order", ""); w.Code != http.StatusServiceUnavailable {
		t.Fatal("api in maintenance:", w.Code)
	}
}

func TestStatelessCORS(t *testing.T) {
	a := newApp(t, cfg(), Options{CORS: &middleware.CORSOptions{Origins: []string{"https://app.test"}}})
	a.Stateless(StatelessOptions{}, func(g *router.Router) {
		g.Get("/api/x", func(c *web.Context) error { return c.Text(200, "x") })
	})
	r := httptest.NewRequest("GET", "/api/x", nil)
	r.Header.Set("Origin", "https://app.test")
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	if w.Header().Get("Access-Control-Allow-Origin") != "https://app.test" {
		t.Fatal(w.Header())
	}
}

func TestRunWrapsSchedulesAndStops(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := cfg()
	c.Port = l.Addr().(*net.TCPAddr).Port
	l.Close()
	a := newApp(t, c, Options{})
	var order []string
	mark := func(s string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Add("X-Order", s)
				next.ServeHTTP(w, r)
			})
		}
	}
	a.Wrap(mark("1"), mark("2"))
	a.ScheduleInWeb = true
	a.OnStop(func(context.Context) error { order = append(order, "a"); return errors.New("late") })
	a.OnStop(func(context.Context) error { order = append(order, "b"); return nil })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.run(ctx) }()
	var res *http.Response
	for range 100 {
		if res, err = http.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", c.Port)); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if got := strings.Join(res.Header.Values("X-Order"), ""); got != "12" {
		t.Fatal("wrap order:", got)
	}
	cancel()
	select {
	case err := <-done:
		if err == nil || err.Error() != "late" || strings.Join(order, "") != "ab" {
			t.Fatal("stop:", err, order)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("did not stop")
	}
}
