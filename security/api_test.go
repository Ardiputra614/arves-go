package security_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/web"
)

func TestEndpointsShowWhatIsOpen(t *testing.T) {
	r := router.New(&web.Kernel{})
	ok := func(c *web.Context) error { return nil }
	r.Get("/", ok).Name("home")
	r.Post("/pay", ok)
	r.Mount("/debug", http.NotFoundHandler())
	r.Group("/admin", func(g *router.Router) {
		g.Use(auth.Required("/login"))
		g.Delete("/users/{id}", ok)
	})
	got := map[string]bool{}
	for _, e := range r.Endpoints() {
		got[e.Method+" "+e.Path] = e.Login
		if e.Login != slices.Contains(e.Middleware, "auth.Required") {
			t.Errorf("%+v", e)
		}
	}
	want := map[string]bool{"GET /": false, "POST /pay": false, "* /debug/*": false, "DELETE /admin/users/{id}": true}
	for k, login := range want {
		if v, ok := got[k]; !ok || v != login {
			t.Errorf("%s: %v in %v", k, login, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected: %v", got)
	}
}

func TestMaxTokenAge(t *testing.T) {
	db := tokenDB(t)
	ctx := context.Background()
	plain, err := auth.IssueToken(ctx, db, 1, "old", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "UPDATE api_tokens SET created_at = ?", time.Now().Add(-100*24*time.Hour).UTC()); err != nil {
		t.Fatal(err)
	}
	call := func() int {
		h := auth.Bearer(db)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		return get(h, "/", "Authorization", "Bearer "+plain).Code
	}
	if call() != 200 {
		t.Fatal("without a limit an old token keeps working")
	}
	t.Setenv("API_TOKEN_MAX_DAYS", "90")
	if call() != 401 {
		t.Fatal("older than API_TOKEN_MAX_DAYS must be refused")
	}
}
