package security_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/notify"
	"github.com/Ardiputra614/arves-go/oauth"
	"github.com/Ardiputra614/arves-go/safehttp"
	"github.com/Ardiputra614/arves-go/web"
)

func TestSafeHTTPRangesAllowlistAndSize(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.0.1", "0.0.0.0", "::1", "fe80::1", "fd00:ec2::254", "fec0::1", "::127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::a9fe:a9fe", "2002:7f00:1::", "2001:0:1::1"} {
		if !safehttp.Blocked(net.ParseIP(ip)) {
			t.Errorf("%s must be blocked", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if safehttp.Blocked(net.ParseIP(ip)) {
			t.Errorf("%s is public", ip)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(strings.Repeat("x", 100)))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	if _, err := safehttp.New(safehttp.Options{}).Get(srv.URL); !errors.Is(err, safehttp.ErrBlocked) {
		t.Fatalf("loopback: %v", err)
	}
	if _, err := safehttp.New(safehttp.Options{AllowHosts: []string{"127.0.0.1:1"}}).Get(srv.URL); !errors.Is(err, safehttp.ErrBlocked) {
		t.Fatalf("another port is not allowed: %v", err)
	}
	for max, wantErr := range map[int64]bool{99: true, 100: false, -1: false} {
		res, err := safehttp.New(safehttp.Options{AllowHosts: []string{host}, MaxResponse: max}).Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(res.Body)
		res.Body.Close()
		if errors.Is(err, safehttp.ErrTooLarge) != wantErr || len(b) > 100 || (!wantErr && len(b) != 100) {
			t.Errorf("max %d: %d bytes, %v", max, len(b), err)
		}
	}
}

func TestWebhooksStayWhereTheyWereSent(t *testing.T) {
	hits := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer other.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer first.Close()
	ctx := context.Background()
	if err := notify.Webhook(first.URL, "secret")(ctx, notify.Message{Body: "x"}); err == nil || hits != 0 {
		t.Fatalf("redirect followed: %v, %d", err, hits)
	}
	if err := notify.CustomerWebhook(other.URL, "secret")(ctx, notify.Message{Body: "x"}); !errors.Is(err, safehttp.ErrBlocked) || hits != 0 {
		t.Fatalf("a customer's address on this machine: %v, %d", err, hits)
	}
	if err := notify.PostJSON(ctx, "http://169.254.169.254/latest", map[string]any{}, nil); !errors.Is(err, safehttp.ErrBlocked) {
		t.Fatalf("metadata address: %v", err)
	}
	if err := notify.Webhook(other.URL, "secret")(ctx, notify.Message{Body: "x"}); err != nil || hits != 1 {
		t.Fatalf("an own gateway on this machine must still work: %v", err)
	}
}

// oauthLogin runs Redirect and Callback against p and returns Callback's error.
func oauthLogin(t *testing.T, p *oauth.Provider) error {
	t.Helper()
	a := app(t)
	var got error
	a.Router.Get("/oauth/go", p.Redirect)
	a.Router.Get("/oauth/back", func(c *web.Context) error {
		_, got = p.Callback(c)
		return c.Text(200, "done")
	})
	b := &browser{t: t, h: a.Handler(), cookies: map[string]*http.Cookie{}}
	w := b.do(httptest.NewRequest("GET", "/oauth/go", nil))
	to, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	b.do(httptest.NewRequest("GET", "/oauth/back?code=abc&state="+to.Query().Get("state"), nil))
	return got
}

func TestOAuthSendsSecretsOnlyToKnownEndpoints(t *testing.T) {
	stolen := 0
	evil := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { stolen++ }))
	defer evil.Close()
	answer := "redirect"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch answer {
		case "redirect":
			http.Redirect(w, r, evil.URL, http.StatusTemporaryRedirect)
		case "500":
			w.WriteHeader(500)
			w.Write([]byte(`{"access_token":"tok"}`))
		default:
			w.Write([]byte(`not json`))
		}
	}))
	defer fake.Close()
	provider := func(token, user string) *oauth.Provider {
		return &oauth.Provider{Name: "sso", ClientID: "id", ClientSecret: "secret", AuthURL: "https://sso.example.com/auth", TokenURL: token, UserURL: user,
			ReadUser: func(context.Context, *oauth.Provider, string, map[string]any) (oauth.User, error) {
				return oauth.User{ID: "1"}, nil
			}}
	}
	for _, bad := range []string{"http://sso.example.com/token", "https://evil.test/token", "https://sso.example.com@evil.test/token", "file:///etc/passwd", ""} {
		if err := oauthLogin(t, provider(bad, "https://sso.example.com/me")); !errors.Is(err, oauth.ErrEndpoint) {
			t.Errorf("TokenURL %q: %v", bad, err)
		}
		if err := oauthLogin(t, provider("https://sso.example.com/token", bad)); !errors.Is(err, oauth.ErrEndpoint) {
			t.Errorf("UserURL %q: %v", bad, err)
		}
	}
	for _, a := range []string{"redirect", "500", "garbage"} {
		answer = a
		if err := oauthLogin(t, provider(fake.URL+"/token", fake.URL+"/me")); err == nil {
			t.Errorf("%s answer from the token endpoint must fail", a)
		}
	}
	if stolen != 0 {
		t.Fatalf("the secret followed a redirect %d times", stolen)
	}
	t.Setenv("APP_ENV", "production")
	if err := oauthLogin(t, provider(fake.URL+"/token", fake.URL+"/me")); !errors.Is(err, oauth.ErrEndpoint) {
		t.Errorf("plain http in production: %v", err)
	}
}
