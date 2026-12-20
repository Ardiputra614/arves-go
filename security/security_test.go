package security_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/safehttp"
	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/web"
)

const key = "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

var views = fstest.MapFS{
	"form.html": {Data: []byte(`{{/* layout: none */}}<form>{{csrf_field .}}<input name="name" value="{{old . "name"}}"><em>{{error . "name"}}</em><b>{{flash . "status"}}</b>{{.Echo}}</form>`)},
}

type productForm struct {
	Name  string `form:"name" validate:"required,max=10"`
	Price int64  `form:"price" validate:"min=0"`
	Admin bool   // no form tag: must never be set from input
}

func app(t *testing.T) *foundation.App {
	t.Helper()
	cfg := config.App{Name: "T", Env: "testing", Key: key, Lang: "en", Timezone: "UTC", Port: 8080, Debug: false}
	a, err := foundation.New(cfg, foundation.Options{Views: views, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	r := a.Router
	r.Get("/form", func(c *web.Context) error { return c.View("form", web.Map{"Echo": c.Query("q")}) }).Name("form")
	r.Post("/form", func(c *web.Context) error {
		var f productForm
		if err := c.Validate(&f); err != nil {
			return err
		}
		if f.Admin {
			return c.Text(500, "mass assignment!")
		}
		c.Session().Flash("status", "saved "+f.Name)
		return c.RedirectRoute("form")
	})
	r.Get("/go", func(c *web.Context) error { return c.Redirect(c.Query("to")) })
	return a
}

// browser keeps cookies between requests, like a real browser.
type browser struct {
	t       *testing.T
	h       http.Handler
	cookies map[string]*http.Cookie
}

func (b *browser) do(req *http.Request) *httptest.ResponseRecorder {
	for _, c := range b.cookies {
		req.AddCookie(c)
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, req)
	for _, c := range w.Result().Cookies() {
		b.cookies[c.Name] = c
	}
	return w
}

func (b *browser) token() string {
	w := b.do(httptest.NewRequest("GET", "/form", nil))
	body := w.Body.String()
	i := strings.Index(body, `name="_token" value="`)
	if i < 0 {
		b.t.Fatalf("no csrf field in %s", body)
	}
	rest := body[i+len(`name="_token" value="`):]
	return rest[:strings.Index(rest, `"`)]
}

func post(path string, form url.Values) *http.Request {
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Referer", "http://example.com/form")
	return r
}

func TestXSSIsEscaped(t *testing.T) {
	b := &browser{t: t, h: app(t).Handler(), cookies: map[string]*http.Cookie{}}
	w := b.do(httptest.NewRequest("GET", "/form?q="+url.QueryEscape(`<script>alert(1)</script>`), nil))
	if strings.Contains(w.Body.String(), "<script>") {
		t.Fatal("script tag reached the page")
	}
}

func TestCSRFIsRequired(t *testing.T) {
	b := &browser{t: t, h: app(t).Handler(), cookies: map[string]*http.Cookie{}}
	b.token()
	if w := b.do(post("/form", url.Values{"name": {"x"}})); w.Code != 419 {
		t.Fatalf("post without token: %d", w.Code)
	}
	if w := b.do(post("/form", url.Values{"name": {"x"}, "_token": {"wrong"}})); w.Code != 419 {
		t.Fatalf("post with wrong token: %d", w.Code)
	}
	other := &browser{t: t, h: b.h, cookies: map[string]*http.Cookie{}}
	if w := other.do(post("/form", url.Values{"name": {"x"}, "_token": {b.token()}})); w.Code != 419 {
		t.Fatalf("token from another session was accepted: %d", w.Code)
	}
}

// A Bearer header skips CSRF only for cookie-less API calls; a browser that
// has a session cookie still needs the token, even if a script adds the header.
func TestBearerDoesNotSkipCSRFForBrowsers(t *testing.T) {
	b := &browser{t: t, h: app(t).Handler(), cookies: map[string]*http.Cookie{}}
	b.token()
	r := post("/form", url.Values{"name": {"x"}})
	r.Header.Set("Authorization", "Bearer anything")
	if w := b.do(r); w.Code != 419 {
		t.Fatalf("browser post with a Bearer header skipped CSRF: %d", w.Code)
	}
	api := &browser{t: t, h: b.h, cookies: map[string]*http.Cookie{}}
	r = post("/form", url.Values{"name": {"x"}})
	r.Header.Set("Authorization", "Bearer anything")
	if w := api.do(r); w.Code == 419 {
		t.Fatalf("cookie-less API call was stopped by CSRF")
	}
}

func TestValidationFlashAndMassAssignment(t *testing.T) {
	b := &browser{t: t, h: app(t).Handler(), cookies: map[string]*http.Cookie{}}
	tok := b.token()
	w := b.do(post("/form", url.Values{"name": {"far too long name"}, "Admin": {"true"}, "admin": {"1"}, "_token": {tok}}))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("invalid form should redirect back: %d %s", w.Code, w.Body.String())
	}
	page := b.do(httptest.NewRequest("GET", "/form", nil)).Body.String()
	if !strings.Contains(page, "may not be longer than 10 characters") || !strings.Contains(page, `value="far too long name"`) {
		t.Fatalf("errors and old input missing: %s", page)
	}
	w = b.do(post("/form", url.Values{"name": {"Kopi"}, "Admin": {"true"}, "_token": {tok}}))
	if w.Code != http.StatusSeeOther {
		t.Fatalf("valid form: %d %s", w.Code, w.Body.String())
	}
	page = b.do(httptest.NewRequest("GET", "/form", nil)).Body.String()
	if !strings.Contains(page, "<b>saved Kopi</b>") {
		t.Fatalf("flash missing: %s", page)
	}
	if strings.Contains(b.do(httptest.NewRequest("GET", "/form", nil)).Body.String(), "saved Kopi") {
		t.Fatal("flash should show only once")
	}
}

func TestValidationJSON(t *testing.T) {
	h := app(t).Handler()
	r := httptest.NewRequest("POST", "/form", strings.NewReader(`{"name":""}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("X-CSRF-Token", "none")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 419 {
		t.Fatalf("json post without session token should be refused: %d", w.Code)
	}
}

func TestSessionTamperingIsIgnored(t *testing.T) {
	b := &browser{t: t, h: app(t).Handler(), cookies: map[string]*http.Cookie{}}
	tok := b.token()
	c := b.cookies["arves_session"]
	c.Value = c.Value[:len(c.Value)-4] + "AAAA"
	if w := b.do(post("/form", url.Values{"name": {"x"}, "_token": {tok}})); w.Code != 419 {
		t.Fatalf("changed cookie was trusted: %d", w.Code)
	}
}

func TestOpenRedirectIsBlocked(t *testing.T) {
	h := app(t).Handler()
	for _, to := range []string{"//evil.com", "https://evil.com", "/\\evil.com", "javascript:alert(1)"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/go?to="+url.QueryEscape(to), nil))
		if loc := w.Header().Get("Location"); loc != "/" {
			t.Errorf("redirect to %q went to %q", to, loc)
		}
	}
}

func TestSecurityHeadersAndCookieFlags(t *testing.T) {
	b := &browser{t: t, h: app(t).Handler(), cookies: map[string]*http.Cookie{}}
	w := b.do(httptest.NewRequest("GET", "/form", nil))
	for _, h := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy", "X-Frame-Options"} {
		if w.Header().Get(h) == "" {
			t.Errorf("missing %s", h)
		}
	}
	c := b.cookies["arves_session"]
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie flags: %+v", c)
	}
}

func TestPathTraversalInStatic(t *testing.T) {
	cfg := config.App{Name: "T", Env: "testing", Key: key, Lang: "en", Timezone: "UTC", Port: 8080}
	a, _ := foundation.New(cfg, foundation.Options{Public: fstest.MapFS{"app.css": {Data: []byte("x")}}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	for _, p := range []string{"/assets/../go.mod", "/assets/%2e%2e/go.mod", "/assets/"} {
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code == 200 && w.Body.String() != "x" {
			t.Errorf("%s served %q", p, w.Body.String())
		}
	}
}

func TestUploadChecksRealType(t *testing.T) {
	cfg := config.App{Name: "T", Env: "testing", Key: key, Lang: "en", Timezone: "UTC", Port: 8080, API: true}
	a, _ := foundation.New(cfg, foundation.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	dir := t.TempDir()
	a.Router.Post("/up", func(c *web.Context) error {
		name, err := c.SaveUpload("photo", dir, web.UploadRules{Types: []string{"image/png"}})
		if err != nil {
			return err
		}
		return c.JSON(200, web.Map{"name": name})
	})
	send := func(filename string, content []byte) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("photo", filename)
		fw.Write(content)
		mw.Close()
		r := httptest.NewRequest("POST", "/up", &buf)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w
	}
	if w := send("shell.png", []byte("<?php system($_GET['c']); ?>")); w.Code != 422 {
		t.Errorf("php disguised as png: %d %s", w.Code, w.Body.String())
	}
	if w := send("x.png", []byte("<html><script>alert(1)</script></html>")); w.Code != 422 {
		t.Errorf("html upload: %d", w.Code)
	}
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00")
	w := send("../../etc/passwd.png", png)
	var out map[string]string
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || strings.Contains(out["name"], "/") || !strings.HasSuffix(out["name"], ".png") {
		t.Errorf("real png: %d %v", w.Code, out)
	}
}

func TestSSRFIsBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "secret") }))
	defer srv.Close()
	if _, err := safehttp.Get(context.Background(), srv.URL); err == nil {
		t.Fatal("loopback address was fetched")
	}
	for _, ip := range []string{"169.254.169.254", "10.0.0.1", "192.168.1.1", "100.64.0.1", "::1", "0.0.0.0",
		"::ffff:127.0.0.1", "::ffff:169.254.169.254", // IPv4-mapped
		"64:ff9b::7f00:1", "64:ff9b::a9fe:a9fe", // NAT64 to 127.0.0.1 and the metadata address
		"2002:7f00:1::1", "2002:a00:1::1", // 6to4 around 127.0.0.1 and 10.0.0.1
		"64:ff9b:1::1", "198.18.0.1", "240.0.0.1", "255.255.255.255", "192.0.0.1", "fc00::1", "fe80::1"} {
		if !safehttp.Blocked(net.ParseIP(ip)) {
			t.Errorf("%s should be blocked", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111", "64:ff9b::808:808", "2002:808:808::1"} {
		if safehttp.Blocked(net.ParseIP(ip)) {
			t.Errorf("public address %s should be allowed", ip)
		}
	}
}

func TestSignedURLTampering(t *testing.T) {
	keys, _ := secure.NewKeyring(key, "")
	signed := keys.SignURL("/invoices/7/download", time.Hour)
	u, _ := url.Parse(signed)
	if !keys.CheckURL(u) {
		t.Fatal("fresh signed url refused")
	}
	bad, _ := url.Parse(strings.Replace(signed, "/7/", "/8/", 1))
	if keys.CheckURL(bad) {
		t.Fatal("changed id accepted")
	}
	old, _ := url.Parse(keys.SignURL("/x", -time.Minute))
	if keys.CheckURL(old) {
		t.Fatal("expired url accepted")
	}
}

func TestKeyRotation(t *testing.T) {
	oldKeys, _ := secure.NewKeyring(key, "")
	sealed, _ := oldKeys.Encrypt([]byte("08123456789"))
	sig := oldKeys.Sign("msg")
	newKeys, _ := secure.NewKeyring("base64:"+"bmV3LWtleS0wMTIzNDU2Nzg5YWJjZGVmMDEyMzQ1Njc4OQ==", key)
	if out, err := newKeys.Decrypt(sealed); err != nil || string(out) != "08123456789" {
		t.Fatalf("old data after rotation: %q %v", out, err)
	}
	if !newKeys.Verify("msg", sig) {
		t.Fatal("old signature after rotation")
	}
	stranger, _ := secure.NewKeyring("base64:"+"b3RoZXIta2V5LTAxMjM0NTY3ODlhYmNkZWYwMTIzNDU2Nzg5", "")
	if _, err := stranger.Decrypt(sealed); err == nil {
		t.Fatal("unknown key decrypted data")
	}
}

func TestBruteForceIsSlowed(t *testing.T) {
	h := middleware.RateLimit(3, time.Minute, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	codes := []int{}
	for i := 0; i < 5; i++ {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/login", nil))
		codes = append(codes, w.Code)
	}
	if codes[2] != 200 || codes[3] != 429 || codes[4] != 429 {
		t.Fatalf("codes = %v", codes)
	}
}
