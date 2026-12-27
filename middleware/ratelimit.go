package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
)

// RateStore counts requests for the rate limiter. Hit counts one request for
// key in a fixed window of length window and returns the count so far in
// that window and the time until it resets. The memory store is the default;
// RedisRateStore shares the counts between servers.
type RateStore interface {
	Hit(ctx context.Context, key string, window time.Duration) (count int64, reset time.Duration, err error)
}

// RateClearer is a RateStore that can forget a key before its window ends.
// Both stores of this package can; auth.Guard uses it to count only the
// wrong passwords.
type RateClearer interface {
	Clear(ctx context.Context, key string, window time.Duration) error
}

// MemoryRateStore counts in this server's memory. It holds at most 100,000
// keys and only ever drops expired ones: a counter that is still running is
// never removed, so a flood of made-up keys cannot reset anybody's count.
// While it is full, new keys share 256 overflow counters per window, so they
// are limited together (refused sooner, never let through without a limit).
// Several servers, or more clients than that? Use RedisRateStore.
func MemoryRateStore() RateStore {
	return &memoryRate{keys: map[string]*rateBucket{}, max: maxRateKeys}
}

type memoryRate struct {
	mu    sync.Mutex
	keys  map[string]*rateBucket
	max   int
	swept time.Time
	// overflow counts new keys while keys is full; at most overflowBuckets
	// per window length.
	overflow map[string]*rateBucket
}

const overflowBuckets = 256

func (m *memoryRate) Hit(_ context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	key = rateKey(key, window)
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if now.Sub(m.swept) >= time.Minute || len(m.keys) >= m.max && now.Sub(m.swept) >= time.Second {
		for k, b := range m.keys {
			if !now.Before(b.reset) {
				delete(m.keys, k)
			}
		}
		m.swept = now
	}
	b := m.keys[key]
	switch {
	case b == nil && len(m.keys) >= m.max:
		b = m.shared(key, window, now)
	case b == nil || !now.Before(b.reset):
		b = &rateBucket{reset: now.Add(window)}
		m.keys[key] = b
	}
	b.count++
	return int64(b.count), b.reset.Sub(now), nil
}

// shared is the overflow counter of key.
func (m *memoryRate) shared(key string, window time.Duration, now time.Time) *rateBucket {
	sum := sha256.Sum256([]byte(key))
	k := strconv.FormatInt(window.Milliseconds(), 10) + ":" + strconv.Itoa(int(sum[0])%overflowBuckets)
	if m.overflow == nil {
		m.overflow = map[string]*rateBucket{}
	}
	b := m.overflow[k]
	if b == nil || !now.Before(b.reset) {
		b = &rateBucket{reset: now.Add(window)}
		m.overflow[k] = b
	}
	return b
}

func (m *memoryRate) Clear(_ context.Context, key string, window time.Duration) error {
	m.mu.Lock()
	delete(m.keys, rateKey(key, window))
	m.mu.Unlock()
	return nil
}

func rateKey(key string, window time.Duration) string {
	sum := sha256.Sum256([]byte(key))
	return strconv.FormatInt(window.Milliseconds(), 10) + ":" + hex.EncodeToString(sum[:16])
}

// RateFailure says what RateLimitWith does when its store fails (Redis is
// down or too slow).
type RateFailure int

const (
	// RateFailClosed answers 503 with Retry-After while the store fails, so
	// a login form is never left without a limit. This is the default.
	RateFailClosed RateFailure = iota
	// RateFailOpen lets requests through without a limit while the store
	// fails. Use it only for routes where availability matters more than
	// the limit.
	RateFailOpen
	// RateFailLocal counts in this server's memory while the store fails:
	// the limit then holds per server instead of for all servers together.
	RateFailLocal
)

// RateOptions sets up RateLimitWith.
type RateOptions struct {
	Limit  int           // requests allowed per window per client
	Window time.Duration // default one minute
	// Key names the client; default the remote IP (IPv6 per /64). Use
	// auth.RateKey to count per logged-in user or API token.
	Key func(*http.Request) string
	// Name keeps the counts of different limits apart in a shared store,
	// for example "login" and "api". Required with Store.
	Name string
	// Store keeps the counts; nil counts in memory, per server.
	Store RateStore
	// OnStoreError says what happens when Store fails. Every failure is
	// logged, whatever the choice.
	OnStoreError RateFailure
	// Timeout bounds each Store call, default 250ms, so a slow Redis never
	// holds requests for long.
	Timeout time.Duration
}

// RateLimitWith is RateLimit with options, including a shared store for apps
// that run on several servers:
//
//	rl := middleware.RedisRateStore(app.Redis, "toko")
//	r.Group("/login", func(g *router.Router) {
//	    g.Use(middleware.RateLimitWith(middleware.RateOptions{
//	        Name: "login", Limit: 10, Window: time.Minute, Store: rl,
//	    }))
//	    g.Post("/", login)
//	})
func RateLimitWith(o RateOptions) func(http.Handler) http.Handler {
	if o.Window <= 0 {
		o.Window = time.Minute
	}
	if o.Key == nil {
		o.Key = clientNet
	}
	local := newLimiter(o.Limit, o.Window, o.Key, maxRateKeys)
	if o.Store == nil {
		return local.middleware
	}
	if o.Name == "" {
		panic("middleware: RateOptions.Name is required with a Store")
	}
	if o.Timeout <= 0 {
		o.Timeout = 250 * time.Millisecond
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), o.Timeout)
			n, reset, err := o.Store.Hit(ctx, o.Name+":"+o.Key(r), o.Window)
			cancel()
			if err != nil {
				slog.ErrorContext(r.Context(), "rate limit: store failed", "name", o.Name, "policy", o.OnStoreError.String(), "err", err)
				switch o.OnStoreError {
				case RateFailOpen:
					next.ServeHTTP(w, r)
				case RateFailLocal:
					local.middleware(next).ServeHTTP(w, r)
				default:
					w.Header().Set("Retry-After", "5")
					http.Error(w, "503 service unavailable: please try again shortly", http.StatusServiceUnavailable)
				}
				return
			}
			left := max(int64(o.Limit)-n, 0)
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(o.Limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.FormatInt(left, 10))
			if n > int64(o.Limit) {
				w.Header().Set("Retry-After", strconv.Itoa(max(int(math.Ceil(reset.Seconds())), 1)))
				http.Error(w, "429 too many requests: please wait and try again", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (f RateFailure) String() string {
	switch f {
	case RateFailOpen:
		return "fail-open"
	case RateFailLocal:
		return "fail-local"
	}
	return "fail-closed"
}

// rateScript counts one hit in a fixed window: the first hit starts the
// window with its expiry, and a key that somehow lost its expiry gets one
// again, so no counter lives forever.
const rateScript = `local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
local ttl = redis.call('PTTL', KEYS[1])
if ttl < 0 then redis.call('PEXPIRE', KEYS[1], ARGV[1]); ttl = tonumber(ARGV[1]) end
return {n, ttl}`

// RedisRateStore counts in Redis, so every server shares one limit. Each
// hit is one atomic script (INCR and expiry together); keys expire with
// their window, so Redis memory stays bounded by the clients of one window.
// Client keys are hashed, so a long or odd key from a request can never
// make a long Redis key. prefix keeps apps on one Redis apart (default
// "arves").
func RedisRateStore(c *redis.Client, prefix string) RateStore {
	if prefix == "" {
		prefix = "arves"
	}
	return redisRate{c: c, prefix: prefix + ":rl:"}
}

type redisRate struct {
	c      *redis.Client
	prefix string
}

func (s redisRate) Hit(ctx context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	v, err := s.c.Eval(ctx, rateScript, []string{s.prefix + rateKey(key, window)}, strconv.FormatInt(max(window.Milliseconds(), 1), 10))
	if err != nil {
		return 0, 0, err
	}
	arr, ok := v.([]any)
	if !ok || len(arr) != 2 {
		return 0, 0, errors.New("rate limit: unexpected reply from Redis")
	}
	n, _ := arr[0].(int64)
	ttl, _ := arr[1].(int64)
	return n, time.Duration(ttl) * time.Millisecond, nil
}

func (s redisRate) Clear(ctx context.Context, key string, window time.Duration) error {
	_, err := s.c.Eval(ctx, `return redis.call('DEL', KEYS[1])`, []string{s.prefix + rateKey(key, window)})
	return err
}
