package tests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/mail"
	"github.com/Ardiputra614/arves-go/queue"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/validate"
	"github.com/Ardiputra614/arves-go/web"
)

// A revoked session is sent back to the same page. "//evil.com/x" looks like
// a page of this site to the router, but a browser reads it as another site.
func TestRevokedSessionIsNotSentToAnotherSite(t *testing.T) {
	db := openDB(t, "")
	a := newApp(t)
	a.Router.Group("", func(g *router.Router) {
		g.Use(auth.Track(db))
		g.Get("/in", func(c *web.Context) error { auth.Login(c, 9); return c.Text(200, "ok") })
		g.Get("/*", func(c *web.Context) error { return c.Text(200, "page") })
	})
	b := newBrowser(a.Handler())
	b.get("/in")
	if err := auth.LogoutEverywhere(context.Background(), db, 9); err != nil {
		t.Fatal(err)
	}
	w := b.get("//evil.com/x")
	if loc := w.Header().Get("Location"); w.Code != 303 || loc != "/" {
		t.Fatalf("got %d %q, want 303 to /", w.Code, loc)
	}
}

func TestActiveLogsOutBlockedAndDeletedUsers(t *testing.T) {
	a := newApp(t)
	active, err := true, error(nil)
	a.Router.Group("", func(g *router.Router) {
		g.Use(auth.Active("/login", func(c *web.Context) (bool, error) { return active, err }))
		g.Get("/in", func(c *web.Context) error { auth.Login(c, 9); return c.Text(200, "ok") })
		g.Get("/me", func(c *web.Context) error {
			if auth.LoggedIn(c) {
				return c.Text(200, "in")
			}
			return c.Text(200, "guest")
		})
	})
	h := a.Handler()
	for name, set := range map[string]func(){
		"blocked": func() { active, err = false, nil },
		"deleted": func() { active, err = true, notFound(t) },
	} {
		active, err = true, nil
		b := newBrowser(h)
		if got := b.get("/me").Body.String(); got != "guest" {
			t.Fatalf("%s: a guest must pass, got %q", name, got)
		}
		b.get("/in")
		if got := b.get("/me").Body.String(); got != "in" {
			t.Fatalf("%s: active user got %q", name, got)
		}
		set()
		if w := b.get("/me"); w.Code != 303 || w.Header().Get("Location") != "/login" {
			t.Fatalf("%s: got %d %q", name, w.Code, w.Header().Get("Location"))
		}
		active, err = true, nil
		if got := b.get("/me").Body.String(); got != "guest" {
			t.Fatalf("%s: the session must end, got %q", name, got)
		}
	}
	// a broken database is not a reason to log anyone out
	b := newBrowser(h)
	b.get("/in")
	active, err = false, errors.New("db down")
	if w := b.get("/me"); w.Code != 500 {
		t.Fatalf("error: got %d", w.Code)
	}
	active, err = true, nil
	if got := b.get("/me").Body.String(); got != "in" {
		t.Fatalf("after the error: %q", got)
	}
}

func notFound(t *testing.T) error {
	_, err := database.For[auth.Device](openDB(t, "")).Find(context.Background(), 1)
	if !database.IsNotFound(err) {
		t.Fatalf("want not found, got %v", err)
	}
	return err
}

func TestLongPasswordIsAMessageNotAnErrorPage(t *testing.T) {
	if _, err := auth.Hash(strings.Repeat("a", auth.MaxPassword)); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Hash(strings.Repeat("a", auth.MaxPassword+1)); !errors.Is(err, auth.ErrPasswordTooLong) {
		t.Fatalf("got %v", err)
	}
	type form struct {
		Password string `form:"password" validate:"required,min=8,maxbytes=72"`
	}
	if err := validate.Struct(form{strings.Repeat("a", 72)}, "id"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{strings.Repeat("a", 73), strings.Repeat("é", 37)} {
		var e validate.Errors
		if err := validate.Struct(form{p}, "id"); !errors.As(err, &e) || e.First("password") != "terlalu panjang" {
			t.Fatalf("%d bytes: %v", len(p), err)
		}
	}
}

type slowMailer struct {
	mu   sync.Mutex
	hold chan struct{}
	got  []mail.Message
}

func (s *slowMailer) Send(_ context.Context, m mail.Message) error {
	<-s.hold
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, m)
	return nil
}

func (s *slowMailer) sent() []mail.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]mail.Message(nil), s.got...)
}

func TestMailLaterDoesNotWaitForTheMailServer(t *testing.T) {
	cfg := config.App{Name: "T", Env: "local", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "en", Timezone: "UTC", Port: 8080}
	a, err := foundation.New(cfg, foundation.Options{Logger: quiet})
	if err != nil {
		t.Fatal(err)
	}
	m := &slowMailer{hold: make(chan struct{})}
	a.Mailer = m
	a.Router.Get("/forgot", func(c *web.Context) error {
		if err := a.MailLater(c.Context(), mail.Message{To: []string{"a@example.com"}, Subject: "Reset"}); err != nil {
			return err
		}
		return c.Text(200, "ok")
	})
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/forgot", nil)) // blocks here if mail is sent in the request
	if w.Code != 200 || len(m.sent()) != 0 {
		t.Fatalf("code %d, sent %d", w.Code, len(m.sent()))
	}
	close(m.hold)
	for i := 0; i < 200 && len(m.sent()) == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if got := m.sent(); len(got) != 1 || got[0].Subject != "Reset" {
		t.Fatalf("got %+v", got)
	}
}

// A reset link in the jobs table must not be readable by someone who can
// only read the database.
func TestMailLaterEncryptsTheJob(t *testing.T) {
	queue.RegisterMigrations()
	db := openDB(t, "")
	cfg := config.App{Name: "T", Env: "local", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "en", Timezone: "UTC", Port: 8080}
	a, err := foundation.New(cfg, foundation.Options{Logger: quiet})
	if err != nil {
		t.Fatal(err)
	}
	q := queue.NewDatabase(db, queue.Options{Logger: quiet})
	a.Queue = q
	m := &slowMailer{hold: make(chan struct{})}
	close(m.hold)
	a.Mailer = m
	ctx := context.Background()
	if err := a.MailLater(ctx, mail.Message{To: []string{"a@example.com"}, Text: "https://x.test/password/reset/1"}); err != nil {
		t.Fatal(err)
	}
	jobs, err := database.For[queue.Job](db).Get(ctx)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs %d, %v", len(jobs), err)
	}
	if b, _ := json.Marshal(jobs[0]); strings.Contains(string(b), "example.com") || strings.Contains(string(b), "reset") {
		t.Fatalf("the job shows the email: %s", b)
	}
	if ran, err := q.RunNext(ctx); err != nil || !ran {
		t.Fatalf("ran %v, %v", ran, err)
	}
	if got := m.sent(); len(got) != 1 || got[0].Text != "https://x.test/password/reset/1" {
		t.Fatalf("got %+v", got)
	}
}
