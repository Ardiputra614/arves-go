// Package oauth logs users in with Google, GitHub and other OAuth 2 providers.
// It uses the authorization code flow with PKCE and a one-time state, so a
// stolen or forged callback is refused.
//
//	google := oauth.Google(os.Getenv("GOOGLE_CLIENT_ID"), os.Getenv("GOOGLE_CLIENT_SECRET"),
//	    app.Config.URL+"/auth/google/callback")
//	r.Get("/auth/google", google.Redirect)
//	r.Get("/auth/google/callback", func(c *web.Context) error {
//	    u, err := google.Callback(c)
//	    if err != nil {
//	        return err
//	    }
//	    // find or create your user by u.Provider + u.ID; trust u.Email only if u.EmailVerified
//	    auth.Login(c, user.ID)
//	    return c.Redirect("/")
//	})
package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/web"
)

// User is who logged in at the provider.
type User struct {
	Provider      string `json:"provider"`
	ID            string `json:"id"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Avatar        string `json:"avatar"`
}

// Provider is one OAuth 2 login. Google and GitHub fill it in; set the fields
// yourself for another provider.
type Provider struct {
	Name         string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	AuthURL      string
	TokenURL     string
	UserURL      string
	Scopes       []string
	// ReadUser turns the provider's user JSON into a User. token is passed for
	// providers that need a second call (GitHub emails).
	ReadUser func(ctx context.Context, p *Provider, token string, body map[string]any) (User, error)
	Client   *http.Client
	// AllowHosts are the hosts that may receive the client secret and the
	// access token (TokenURL and UserURL). Empty allows only the host of
	// AuthURL. Google and GitHub fill it in.
	AllowHosts []string
}

// ErrEndpoint means TokenURL or UserURL is not one the secret may be sent to.
var ErrEndpoint = errors.New("oauth: TokenURL and UserURL must use https and a host in AllowHosts")

// checkEndpoint refuses plain http and unknown hosts. A mock provider on this
// machine is fine outside production.
func (p *Provider) checkEndpoint(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return ErrEndpoint
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if os.Getenv("APP_ENV") != "production" && (host == "localhost" || ip != nil && ip.IsLoopback()) {
		return nil
	}
	allowed := p.AllowHosts
	if len(allowed) == 0 {
		auth, err := url.Parse(p.AuthURL)
		if err != nil {
			return ErrEndpoint
		}
		allowed = []string{auth.Hostname()}
	}
	if u.Scheme != "https" || !slices.ContainsFunc(allowed, func(a string) bool { return strings.EqualFold(a, host) }) {
		return fmt.Errorf("%w: %s", ErrEndpoint, u.Host)
	}
	return nil
}

// Google logs in with a Google account (scopes openid, email, profile).
func Google(clientID, secret, redirectURL string) *Provider {
	return &Provider{
		Name: "google", ClientID: clientID, ClientSecret: secret, RedirectURL: redirectURL,
		AuthURL:    "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:   "https://oauth2.googleapis.com/token",
		UserURL:    "https://openidconnect.googleapis.com/v1/userinfo",
		Scopes:     []string{"openid", "email", "profile"},
		AllowHosts: []string{"oauth2.googleapis.com", "openidconnect.googleapis.com"},
		ReadUser: func(_ context.Context, p *Provider, _ string, b map[string]any) (User, error) {
			return User{Provider: p.Name, ID: str(b["sub"]), Email: str(b["email"]), EmailVerified: b["email_verified"] == true,
				Name: str(b["name"]), Avatar: str(b["picture"])}, nil
		},
	}
}

// GitHub logs in with a GitHub account (scope user:email).
func GitHub(clientID, secret, redirectURL string) *Provider {
	return &Provider{
		Name: "github", ClientID: clientID, ClientSecret: secret, RedirectURL: redirectURL,
		AuthURL:    "https://github.com/login/oauth/authorize",
		TokenURL:   "https://github.com/login/oauth/access_token",
		UserURL:    "https://api.github.com/user",
		Scopes:     []string{"read:user", "user:email"},
		AllowHosts: []string{"github.com", "api.github.com"},
		ReadUser: func(ctx context.Context, p *Provider, token string, b map[string]any) (User, error) {
			u := User{Provider: p.Name, ID: str(b["id"]), Name: str(b["name"]), Avatar: str(b["avatar_url"])}
			if u.Name == "" {
				u.Name = str(b["login"])
			}
			// The profile email may be unverified or hidden; ask for the primary verified one.
			var emails []struct {
				Email    string `json:"email"`
				Primary  bool   `json:"primary"`
				Verified bool   `json:"verified"`
			}
			if err := p.getJSON(ctx, strings.TrimSuffix(p.UserURL, "/user")+"/user/emails", token, &emails); err == nil {
				for _, e := range emails {
					if e.Primary && e.Verified {
						u.Email, u.EmailVerified = e.Email, true
					}
				}
			}
			return u, nil
		},
	}
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return fmt.Sprintf("%.0f", x)
	case json.Number:
		return x.String()
	}
	return ""
}

// client never follows a redirect: the next address was not checked and
// would get the client secret or the token.
func (p *Provider) client() *http.Client {
	c := http.Client{Timeout: 10 * time.Second}
	if p.Client != nil {
		c = *p.Client
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

func (p *Provider) key(s string) string { return "oauth_" + p.Name + "_" + s }

// Redirect sends the browser to the provider's login page.
func (p *Provider) Redirect(c *web.Context) error {
	state, verifier := secure.RandomToken(24), secure.RandomToken(48)
	s := c.Session()
	s.Put(p.key("state"), state)
	s.Put(p.key("verifier"), verifier)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id":             {p.ClientID},
		"redirect_uri":          {p.RedirectURL},
		"response_type":         {"code"},
		"scope":                 {strings.Join(p.Scopes, " ")},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	return c.RedirectAway(p.AuthURL + "?" + q.Encode())
}

// ErrState means the callback did not come from the login we started:
// it was forged, replayed, or the session expired. Ask the user to try again.
var ErrState = errors.New("oauth: the login link is invalid or expired; please try again")

// Callback finishes the login and returns the provider's user.
func (p *Provider) Callback(c *web.Context) (User, error) {
	s := c.Session()
	want, verifier := s.GetString(p.key("state")), s.GetString(p.key("verifier"))
	s.Forget(p.key("state")) // a state works once
	s.Forget(p.key("verifier"))
	if e := c.Query("error"); e != "" {
		return User{}, fmt.Errorf("oauth: %s refused the login: %s", p.Name, e)
	}
	got := c.Query("state")
	if want == "" || got == "" || subtle.ConstantTimeCompare([]byte(want), []byte(got)) != 1 {
		return User{}, ErrState
	}
	code := c.Query("code")
	if code == "" {
		return User{}, ErrState
	}
	// both addresses are checked before anything secret leaves
	if err := p.checkEndpoint(p.TokenURL); err != nil {
		return User{}, err
	}
	if err := p.checkEndpoint(p.UserURL); err != nil {
		return User{}, err
	}
	ctx := c.Context()
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {p.RedirectURL},
		"client_id":     {p.ClientID},
		"client_secret": {p.ClientSecret},
		"code_verifier": {verifier},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := p.client().Do(req)
	if err != nil {
		return User{}, fmt.Errorf("oauth: token request to %s: %w", p.Name, err)
	}
	defer res.Body.Close()
	var tok struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&tok); err != nil || res.StatusCode != http.StatusOK || tok.AccessToken == "" {
		if tok.Error != "" {
			return User{}, fmt.Errorf("oauth: %s refused the code: %s", p.Name, tok.Error)
		}
		return User{}, fmt.Errorf("oauth: %s gave no access token (status %d)", p.Name, res.StatusCode)
	}
	var body map[string]any
	if err := p.getJSON(ctx, p.UserURL, tok.AccessToken, &body); err != nil {
		return User{}, err
	}
	u, err := p.ReadUser(ctx, p, tok.AccessToken, body)
	if err == nil && u.ID == "" {
		err = fmt.Errorf("oauth: %s did not say who logged in", p.Name)
	}
	return u, err
}

func (p *Provider) getJSON(ctx context.Context, u, token string, out any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	res, err := p.client().Do(req)
	if err != nil {
		return fmt.Errorf("oauth: %s user request: %w", p.Name, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("oauth: %s user request: status %d", p.Name, res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}
