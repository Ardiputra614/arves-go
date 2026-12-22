package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/secure"
)

// A new visitor gets a cookie only when the request needs one.
func TestCookieOnlyWhenNeeded(t *testing.T) {
	keys, err := secure.NewKeyring("base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", "")
	if err != nil {
		t.Fatal(err)
	}
	call := func(req *http.Request, fn func(w http.ResponseWriter, r *http.Request)) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		Sessions(keys, SessionOptions{})(http.HandlerFunc(fn)).ServeHTTP(w, req)
		return w
	}
	get := func() *http.Request { return httptest.NewRequest("GET", "/", nil) }
	public := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60, s-maxage=600")
	}

	none := map[string]func(*Session){
		"untouched":      nil,
		"read only":      func(s *Session) { s.Get("x"); s.Flashed("x") },
		"forget nothing": func(s *Session) { s.Forget("x") },
	}
	for name, fn := range none {
		w := call(get(), func(w http.ResponseWriter, r *http.Request) {
			public(w, r)
			if fn != nil {
				fn(PeekSession(r.Context()))
			}
			w.Write([]byte("ok"))
		})
		if n := len(w.Result().Cookies()); n != 0 {
			t.Errorf("%s: %d cookies, want none", name, n)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=60, s-maxage=600" {
			t.Errorf("%s: Cache-Control changed to %q", name, cc)
		}
	}

	need := map[string]func(r *http.Request){
		"SessionFrom":     func(r *http.Request) { _ = SessionFrom(r.Context()).Token },
		"Put":             func(r *http.Request) { PeekSession(r.Context()).Put("a", "b") },
		"Flash":           func(r *http.Request) { PeekSession(r.Context()).Flash("a", "b") },
		"token in a page": func(r *http.Request) { _ = csrfToken{PeekSession(r.Context())}.String() },
	}
	for name, fn := range need {
		w := call(get(), func(w http.ResponseWriter, r *http.Request) {
			public(w, r)
			fn(r)
			w.Write([]byte("ok"))
		})
		if n := len(w.Result().Cookies()); n != 1 {
			t.Errorf("%s: %d cookies, want 1", name, n)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "private, max-age=60" {
			t.Errorf("%s: a response with a cookie must be private, got %q", name, cc)
		}
	}

	// A returning visitor keeps the cookie, gets no new one, and a page with
	// their token is still private.
	var token string
	first := call(get(), func(w http.ResponseWriter, r *http.Request) {
		token = csrfToken{PeekSession(r.Context())}.String()
	})
	again := get()
	again.AddCookie(first.Result().Cookies()[0])
	w := call(again, func(w http.ResponseWriter, r *http.Request) {
		public(w, r)
		if got := (csrfToken{PeekSession(r.Context())}).String(); got != token {
			t.Errorf("token changed: %q != %q", got, token)
		}
		w.Write([]byte("ok"))
	})
	if len(w.Result().Cookies()) != 0 || !strings.HasPrefix(w.Header().Get("Cache-Control"), "private") {
		t.Errorf("returning visitor: cookies %v, Cache-Control %q", w.Result().Cookies(), w.Header().Get("Cache-Control"))
	}

	// A form posted without ever getting a cookie is still refused.
	post := httptest.NewRequest("POST", "/", strings.NewReader("_token=guess"))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = httptest.NewRecorder()
	Sessions(keys, SessionOptions{})(CSRF(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("handler ran without a CSRF token")
	}))).ServeHTTP(w, post)
	if w.Code != 419 {
		t.Errorf("status %d, want 419", w.Code)
	}

	// The test probe forces a cookie and reports its token.
	probed := ""
	probe := get()
	probe = probe.WithContext(WithTokenProbe(probe.Context(), func(s string) { probed = s }))
	w = call(probe, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	if probed == "" || len(w.Result().Cookies()) != 1 {
		t.Errorf("probe: token %q, cookies %d", probed, len(w.Result().Cookies()))
	}
}
