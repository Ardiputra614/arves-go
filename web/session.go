package web

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/secure"
)

// Session keeps small values between requests in an encrypted cookie.
// Nothing is stored on the server, so it works with many app instances.
// Keep it small (the cookie limit is about 4 KB): ids and short messages.
//
// A new visitor gets the cookie only when the request needs it: something was
// stored or flashed, the CSRF token was put in a page, or the handler asked for
// the session with c.Session() or SessionFrom. Other pages carry no cookie, so
// a CDN can share them.
type Session struct {
	Values  map[string]any `json:"v,omitempty"`
	Flashes map[string]any `json:"f,omitempty"` // read once, on the next request
	Token   string         `json:"t"`           // CSRF token
	Expires int64          `json:"e"`
	// Remember keeps the session this many seconds instead of the normal
	// lifetime ("remember me"); 0 uses SessionOptions.Lifetime.
	Remember int64          `json:"rm,omitempty"`
	old      map[string]any // flashes from the previous request
	changed  bool
	fresh    bool // no valid session cookie came with the request
	inPage   bool // the CSRF token was written into the response
}

// use marks that the app holds this session, so a new visitor's cookie (and
// with it the CSRF token) must be saved.
func (s *Session) use() {
	if s.fresh {
		s.changed = true
	}
}

// csrfToken is the CSRF token handed to views. Only printing it needs the
// cookie, so a page without a form or meta tag stays free of one.
type csrfToken struct{ s *Session }

func (t csrfToken) String() string {
	t.s.inPage = true
	t.s.use()
	return t.s.Token
}

// MarshalText lets the token be written as JSON or inside a script.
func (t csrfToken) MarshalText() ([]byte, error) { return []byte(t.String()), nil }

// Get returns a value, or nil.
func (s *Session) Get(key string) any { return s.Values[key] }

// GetString returns a value as text, or "".
func (s *Session) GetString(key string) string { v, _ := s.Values[key].(string); return v }

// Put stores a value.
func (s *Session) Put(key string, v any) {
	if s.Values == nil {
		s.Values = map[string]any{}
	}
	s.Values[key] = v
	s.changed = true
}

// Forget removes a value.
func (s *Session) Forget(key string) {
	if _, ok := s.Values[key]; !ok && s.fresh {
		return
	}
	delete(s.Values, key)
	s.changed = true
}

// Flash stores a value for the next request only, such as "Produk disimpan".
func (s *Session) Flash(key string, v any) {
	if s.Flashes == nil {
		s.Flashes = map[string]any{}
	}
	s.Flashes[key] = v
	s.changed = true
}

// RememberFor keeps this session for d, even after the browser closes, for a
// "remember me" box. Each visit in the second half of d extends it again.
func (s *Session) RememberFor(d time.Duration) {
	s.Remember = int64(d.Seconds())
	s.changed = true
}

// Flashed returns a value flashed by the previous request.
func (s *Session) Flashed(key string) any { return s.old[key] }

// Regenerate gives the session a new CSRF token and drops all values.
// Call it on login and logout to stop session fixation.
func (s *Session) Regenerate() {
	s.Values = map[string]any{}
	s.Remember = 0
	s.Token = secure.RandomToken(32)
	s.changed = true
}

// RenewToken gives the session a new CSRF token and keeps its values, for
// a privilege change. Forms opened before need a reload.
func (s *Session) RenewToken() {
	s.Token = secure.RandomToken(32)
	s.changed = true
}

type sessionKey struct{}

// SessionFrom returns the session of a request, or nil when Sessions is not
// used. A new visitor then gets the session cookie; to only read values use
// PeekSession.
func SessionFrom(ctx context.Context) *Session {
	s := PeekSession(ctx)
	if s != nil {
		s.use()
	}
	return s
}

// PeekSession is SessionFrom for code that only reads, such as a "logged in?"
// check on a public page: it does not send a new visitor a cookie. Put, Flash
// and Regenerate still save the session.
func PeekSession(ctx context.Context) *Session {
	s, _ := ctx.Value(sessionKey{}).(*Session)
	return s
}

type tokenProbeKey struct{}

// WithTokenProbe is for test clients such as arvestest: the request gets a
// session cookie even on a page without a form, and got receives its CSRF
// token. Only code inside this process can set it, never a network request.
func WithTokenProbe(ctx context.Context, got func(token string)) context.Context {
	return context.WithValue(ctx, tokenProbeKey{}, got)
}

// Session returns the request's session. It panics when the Sessions
// middleware is missing, which is a setup mistake seen at once while coding.
func (c *Context) Session() *Session {
	s := SessionFrom(c.Request.Context())
	if s == nil {
		panic("web: Session() needs the Sessions middleware (foundation adds it when APP_KEY is set)")
	}
	return s
}

// SessionOptions changes the session cookie.
type SessionOptions struct {
	Name     string        // cookie name, default "arves_session"
	Lifetime time.Duration // default 2 hours
	Secure   bool          // send only over HTTPS; turn on in production
}

// SessionCookie is the default name of the session cookie.
const SessionCookie = "arves_session"

// NoSession reports whether the browser sent no session cookie at all, so
// the request cannot use anyone's login. See foundation.StatelessOptions.Only.
func NoSession(r *http.Request) bool {
	_, err := r.Cookie(SessionCookie)
	return err != nil
}

// Sessions loads the session from its cookie and saves it after the handler.
func Sessions(keys *secure.Keyring, o SessionOptions) func(http.Handler) http.Handler {
	if o.Name == "" {
		o.Name = SessionCookie
	}
	if o.Lifetime == 0 {
		o.Lifetime = 2 * time.Hour
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := load(keys, r, o)
			probe, _ := r.Context().Value(tokenProbeKey{}).(func(string))
			sw := &sessionWriter{ResponseWriter: w, save: func() {
				if probe != nil {
					s.use()
					probe(s.Token)
				}
				saveSession(keys, w, s, o)
			}}
			next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), sessionKey{}, s)))
			sw.flush()
		})
	}
}

func load(keys *secure.Keyring, r *http.Request, o SessionOptions) *Session {
	s := &Session{}
	if ck, err := r.Cookie(o.Name); err == nil {
		if raw, err := keys.Decrypt(ck.Value); err == nil {
			if json.Unmarshal(raw, s) == nil && s.Expires > time.Now().Unix() && s.Token != "" {
				s.old, s.Flashes = s.Flashes, nil
				if len(s.old) > 0 {
					s.changed = true // flashes were read; save without them
				}
				if s.Remember > 0 && s.Expires-time.Now().Unix() < s.Remember/2 {
					s.changed = true // a remembered session slides forward
				}
				return s
			}
		}
	}
	return &Session{Token: secure.RandomToken(32), fresh: true}
}

// maxCookieBytes stays under the 4096 bytes browsers accept for one cookie,
// leaving room for its attributes.
const maxCookieBytes = 3900

// keepPrivate stops a shared cache from storing a response that holds one
// visitor's cookie or CSRF token, even if the handler marked it public.
func keepPrivate(h http.Header) {
	old := h.Get("Cache-Control")
	if old == "" {
		return
	}
	kept := []string{"private"}
	for _, part := range strings.Split(old, ",") {
		part = strings.TrimSpace(part)
		name, _, _ := strings.Cut(strings.ToLower(part), "=")
		if name != "public" && name != "private" && name != "s-maxage" && name != "" {
			kept = append(kept, part)
		}
	}
	h.Set("Cache-Control", strings.Join(kept, ", "))
}

func saveSession(keys *secure.Keyring, w http.ResponseWriter, s *Session, o SessionOptions) {
	if s.changed || s.inPage {
		keepPrivate(w.Header())
	}
	if !s.changed {
		return
	}
	life := o.Lifetime
	if s.Remember > 0 {
		life = time.Duration(s.Remember) * time.Second
	}
	s.Expires = time.Now().Add(life).Unix()
	raw, err := json.Marshal(s)
	if err != nil {
		return
	}
	val, err := keys.Encrypt(raw)
	if err != nil {
		return
	}
	// Browsers silently drop a cookie over about 4 KB, which would log the
	// user out and break every form. Keep the old cookie and say why.
	if len(o.Name)+len(val) > maxCookieBytes {
		slog.Default().Error("session too large for a cookie; changes not saved (keep big data in the database)",
			"bytes", len(o.Name)+len(val), "limit", maxCookieBytes)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: o.Name, Value: val, Path: "/", HttpOnly: true, Secure: o.Secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(life.Seconds()),
	})
}

// sessionWriter saves the cookie right before the first byte of the response,
// because headers cannot change after that.
type sessionWriter struct {
	http.ResponseWriter
	save  func()
	saved bool
}

func (w *sessionWriter) flush() {
	if !w.saved {
		w.saved = true
		w.save()
	}
}

func (w *sessionWriter) WriteHeader(code int) { w.flush(); w.ResponseWriter.WriteHeader(code) }
func (w *sessionWriter) Write(b []byte) (int, error) {
	w.flush()
	return w.ResponseWriter.Write(b)
}
func (w *sessionWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// CSRF refuses POST, PUT, PATCH and DELETE requests that do not carry the
// session's token in the _token form field or the X-CSRF-Token header.
// Put {{csrf_field .}} in every form; htmx can send the header from a meta tag.
// A request with an "Authorization: Bearer" header and no session cookie is an
// API client, not a browser form, so it skips the check: browsers never add
// that header to a cross-site request on their own.
func CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if bearerOnly(r) {
			next.ServeHTTP(w, r)
			return
		}
		s := PeekSession(r.Context())
		sent := r.Header.Get("X-CSRF-Token")
		if sent == "" {
			sent = r.PostFormValue("_token")
		}
		if s == nil || sent == "" || subtle.ConstantTimeCompare([]byte(sent), []byte(s.Token)) != 1 {
			http.Error(w, "419 page expired: refresh the page and try again", 419)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// bearerOnly reports an API call: a Bearer token and no session cookie.
func bearerOnly(r *http.Request) bool {
	h := r.Header.Get("Authorization")
	if len(h) < 8 || !strings.EqualFold(h[:7], "bearer ") {
		return false
	}
	s := PeekSession(r.Context())
	return s == nil || s.fresh
}
