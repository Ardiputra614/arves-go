package oauth_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/arvestest"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/oauth"
	"github.com/Ardiputra614/arves-go/web"
)

func TestGitHubFlow(t *testing.T) {
	var challenge string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			r.ParseForm()
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if r.Form.Get("code") != "good" || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"access_token": "tok"})
		case "/user":
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(401)
				return
			}
			w.Write([]byte(`{"id": 42, "login": "budi", "avatar_url": "https://a/x.png"}`))
		case "/user/emails":
			w.Write([]byte(`[{"email":"lama@x.com","primary":false,"verified":true},{"email":"budi@x.com","primary":true,"verified":true}]`))
		}
	}))
	defer fake.Close()

	cfg := config.App{Name: "T", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "en", Timezone: "UTC", Port: 8080}
	app, err := foundation.New(cfg, foundation.Options{})
	if err != nil {
		t.Fatal(err)
	}
	gh := oauth.GitHub("id", "secret", "http://arves.test/cb")
	gh.AuthURL, gh.TokenURL, gh.UserURL = fake.URL+"/authorize", fake.URL+"/token", fake.URL+"/user"
	app.Router.Get("/login/github", gh.Redirect)
	app.Router.Get("/cb", func(c *web.Context) error {
		u, err := gh.Callback(c)
		if err != nil {
			return c.Text(400, err.Error())
		}
		return c.JSON(200, u)
	})
	c := arvestest.New(t, app.Handler())
	res := c.Get("/login/github")
	loc, _ := url.Parse(res.Header.Get("Location"))
	q := loc.Query()
	challenge = q.Get("code_challenge")
	if !strings.HasPrefix(loc.String(), fake.URL+"/authorize") || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("redirect: %s", loc)
	}
	// a forged state is refused
	c.Get("/cb?state=palsu&code=good").AssertStatus(400).AssertSee("invalid or expired")
	// the real state was used up by that try, so start again
	res = c.Get("/login/github")
	loc, _ = url.Parse(res.Header.Get("Location"))
	challenge = loc.Query().Get("code_challenge")
	state := loc.Query().Get("state")
	c.Get("/cb?code=good&state="+state).AssertOK().AssertSee(`"id":"42"`, `"email":"budi@x.com"`, `"email_verified":true`, `"name":"budi"`)
	// replaying the same callback fails: the state works once
	c.Get("/cb?code=good&state=" + state).AssertStatus(400)
}
