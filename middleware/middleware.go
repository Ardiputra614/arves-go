// Package middleware holds the standard layers every request goes through.
// foundation.New adds RequestID, Logger, SecureHeaders and BodyLimit for you.
package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/web"
)

// RequestID gives each request an id, shown in logs and error pages.
// An incoming X-Request-ID is kept when it is short and plain.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if !plainID(id) {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(web.WithRequestID(r.Context(), id)))
	})
}

func plainID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

type recorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

func (r *recorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// Logger writes one line per request: method, path, status, size and time.
func Logger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &recorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)
			if rec.status == 0 {
				rec.status = http.StatusOK
			}
			log.Info("request",
				"method", r.Method, "path", r.URL.Path, "status", rec.status,
				"bytes", rec.bytes, "ms", time.Since(start).Milliseconds(),
				"request_id", web.RequestIDFrom(r.Context()))
		})
	}
}

// DefaultCSP allows only this site's own scripts, styles and images.
const DefaultCSP = "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'; form-action 'self'"

// SecureHeaders sets headers that protect against common browser attacks.
// HSTS is only sent in production, so local http keeps working.
func SecureHeaders(production bool, csp string) func(http.Handler) http.Handler {
	if csp == "" {
		csp = DefaultCSP
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
			h.Set("X-Frame-Options", "SAMEORIGIN")
			h.Set("Content-Security-Policy", csp)
			if production {
				h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimit refuses request bodies larger than max bytes with 413.
func BodyLimit(max int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > max {
				http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, max)
			next.ServeHTTP(w, r)
		})
	}
}

// CORSOptions lists which other sites may call this API from a browser.
type CORSOptions struct {
	Origins []string // for example https://app.example.com; "*" allows any
	Methods []string
	Headers []string
	// Credentials lets the listed origins send cookies. It is ignored for
	// "*": letting every site send a user's cookies would let any page act
	// as that user.
	Credentials bool
	MaxAge      time.Duration
}

// CORS answers browser preflight requests and adds CORS headers for the
// listed origins. Requests from other origins get no CORS headers.
func CORS(o CORSOptions) func(http.Handler) http.Handler {
	if len(o.Methods) == 0 {
		o.Methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
	}
	if len(o.Headers) == 0 {
		o.Headers = []string{"Content-Type", "Authorization", "X-Request-ID"}
	}
	if o.MaxAge == 0 {
		o.MaxAge = 10 * time.Minute
	}
	allowAll := false
	allowed := map[string]bool{}
	for _, s := range o.Origins {
		if s == "*" {
			allowAll = true
		}
		allowed[strings.TrimSuffix(s, "/")] = true
	}
	creds := o.Credentials && !allowAll
	methods, headers := strings.Join(o.Methods, ", "), strings.Join(o.Headers, ", ")
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if !allowAll {
				// The answer depends on Origin, so caches must keep one copy per origin.
				w.Header().Add("Vary", "Origin")
			}
			if origin == "" || !(allowAll || allowed[origin]) {
				next.ServeHTTP(w, r)
				return
			}
			h := w.Header()
			if allowAll {
				h.Set("Access-Control-Allow-Origin", "*")
			} else {
				h.Set("Access-Control-Allow-Origin", origin)
			}
			if creds {
				h.Set("Access-Control-Allow-Credentials", "true")
			}
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				h.Set("Access-Control-Allow-Methods", methods)
				h.Set("Access-Control-Allow-Headers", headers)
				h.Set("Access-Control-Max-Age", strconv.Itoa(int(o.MaxAge.Seconds())))
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RateLimit allows each client limit requests per window, then answers 429
// with Retry-After. The client is the remote IP (IPv6 addresses count per
// /64 network, so one host cannot dodge the limit by changing addresses)
// unless key says otherwise, for example the logged-in user id.
//
// Counts are kept in memory, per app instance: with several servers behind a
// load balancer each server counts on its own. RateLimitWith with
// RedisRateStore shares one limit between servers. At most 100,000 clients are
// tracked; when more arrive at once, the extra ones are refused until old
// entries expire, so a flood of new addresses cannot use up the memory.
func RateLimit(limit int, window time.Duration, key func(*http.Request) string) func(http.Handler) http.Handler {
	return newLimiter(limit, window, key, maxRateKeys).middleware
}

const maxRateKeys = 100_000

type rateBucket struct {
	count int
	reset time.Time
}

type limiter struct {
	limit   int
	window  time.Duration
	key     func(*http.Request) string
	max     int
	mu      sync.Mutex
	buckets map[string]*rateBucket
	swept   time.Time
}

func newLimiter(limit int, window time.Duration, key func(*http.Request) string, max int) *limiter {
	if key == nil {
		key = clientNet
	}
	if window <= 0 {
		window = time.Minute
	}
	return &limiter{limit: limit, window: window, key: key, max: max, buckets: map[string]*rateBucket{}}
}

// allow counts one request. Expired entries are removed while counting, at
// most once per window, so no background goroutine is needed.
func (l *limiter) allow(k string, now time.Time) (ok bool, left int, wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// When full, look for expired entries at most once a second, so a flood
	// cannot make every request walk the whole table.
	if now.Sub(l.swept) >= l.window || len(l.buckets) >= l.max && now.Sub(l.swept) >= time.Second {
		for key, b := range l.buckets {
			if now.After(b.reset) {
				delete(l.buckets, key)
			}
		}
		l.swept = now
	}
	b := l.buckets[k]
	if b == nil || now.After(b.reset) {
		if b == nil && len(l.buckets) >= l.max {
			return false, 0, l.window // too many clients right now
		}
		b = &rateBucket{reset: now.Add(l.window)}
		l.buckets[k] = b
	}
	b.count++
	return b.count <= l.limit, max(l.limit-b.count, 0), b.reset.Sub(now)
}

func (l *limiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, left, wait := l.allow(l.key(r), time.Now())
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(l.limit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(left))
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			http.Error(w, "429 too many requests: please wait and try again", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ClientKey is the default rate limit key: the client IP, with IPv6
// addresses cut to their /64 network so one host cannot dodge a limit by
// changing addresses.
func ClientKey(r *http.Request) string { return clientNet(r) }

// clientNet is ClientIP, with IPv6 addresses cut to their /64 network.
func clientNet(r *http.Request) string {
	ip := ClientIP(r)
	if p := net.ParseIP(ip); p != nil && p.To4() == nil {
		return p.Mask(net.CIDRMask(64, 128)).String() + "/64"
	}
	return ip
}

// ClientIP returns the remote IP of a request. It does not trust
// X-Forwarded-For, which anyone can send; put the app behind a proxy that
// sets RemoteAddr correctly, or pass your own key to RateLimit.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// isAlivePath tells the paths that say the process runs. They answer during
// maintenance too, or a monitor would restart an app that is down on purpose.
func isAlivePath(p string) bool { return p == "/health" || p == "/healthz" || p == "/livez" }

// Maintenance answers 503 while file exists (made by `arves down`). A visitor
// who opens /?secret=... with the secret from that file gets a cookie and
// can use the site, so you can check it before going live again. /health,
// /healthz and /livez keep answering.
func Maintenance(file string) func(http.Handler) http.Handler {
	var mu sync.Mutex
	var checked time.Time
	var down bool
	var secret string
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			if time.Since(checked) > time.Second {
				checked = time.Now()
				b, err := os.ReadFile(file)
				down, secret = err == nil, strings.TrimSpace(string(b))
			}
			isDown, sec := down, secret
			mu.Unlock()
			if !isDown || isAlivePath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			if sec != "" {
				if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("secret")), []byte(sec)) == 1 {
					http.SetCookie(w, &http.Cookie{Name: "arves_bypass", Value: sec, Path: "/", HttpOnly: true, Secure: IsHTTPS(r), SameSite: http.SameSiteLaxMode})
					http.Redirect(w, r, "/", http.StatusSeeOther)
					return
				}
				if c, err := r.Cookie("arves_bypass"); err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(sec)) == 1 {
					next.ServeHTTP(w, r)
					return
				}
			}
			w.Header().Set("Retry-After", "60")
			http.Error(w, "503 the site is being updated, please come back in a moment", http.StatusServiceUnavailable)
		})
	}
}
