package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/redis"
)

type fakeStore struct {
	mu   sync.Mutex
	n    map[string]int64
	fail bool
}

func (f *fakeStore) Hit(_ context.Context, key string, _ time.Duration) (int64, time.Duration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return 0, 0, errors.New("down")
	}
	if f.n == nil {
		f.n = map[string]int64{}
	}
	f.n[key]++
	return f.n[key], 30 * time.Second, nil
}

func hit(h http.Handler, remote string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = remote
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var okHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

func TestRateLimitWithStore(t *testing.T) {
	st := &fakeStore{}
	h := RateLimitWith(RateOptions{Name: "login", Limit: 2, Window: time.Minute, Store: st})(okHandler)
	for i := range 2 {
		if w := hit(h, "1.2.3.4:1"); w.Code != 200 {
			t.Fatalf("hit %d: %d", i, w.Code)
		}
	}
	w := hit(h, "1.2.3.4:1")
	if w.Code != 429 || w.Header().Get("Retry-After") != "30" || w.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("third hit: %d %v", w.Code, w.Header())
	}
	// X-Forwarded-For from an untrusted client does not give a new quota.
	if w := hit(h, "1.2.3.4:2", "X-Forwarded-For", "9.9.9.9"); w.Code != 429 {
		t.Fatalf("a forged X-Forwarded-For got a fresh quota: %d", w.Code)
	}
	if w := hit(h, "5.6.7.8:1"); w.Code != 200 {
		t.Fatalf("another client: %d", w.Code)
	}
	if _, ok := st.n["login:1.2.3.4"]; !ok {
		t.Fatalf("the key must carry the limit's name: %v", st.n)
	}
}

func TestRateLimitStoreFailurePolicy(t *testing.T) {
	st := &fakeStore{fail: true}
	closed := RateLimitWith(RateOptions{Name: "a", Limit: 1, Store: st})(okHandler)
	if w := hit(closed, "1.1.1.1:1"); w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("fail-closed is the default: %d", w.Code)
	}
	open := RateLimitWith(RateOptions{Name: "a", Limit: 1, Store: st, OnStoreError: RateFailOpen})(okHandler)
	for range 3 {
		if w := hit(open, "1.1.1.1:1"); w.Code != 200 {
			t.Fatalf("fail-open: %d", w.Code)
		}
	}
	local := RateLimitWith(RateOptions{Name: "a", Limit: 1, Store: st, OnStoreError: RateFailLocal})(okHandler)
	if w := hit(local, "1.1.1.1:1"); w.Code != 200 {
		t.Fatalf("fail-local first: %d", w.Code)
	}
	if w := hit(local, "1.1.1.1:1"); w.Code != 429 {
		t.Fatalf("fail-local must still limit: %d", w.Code)
	}
}

func TestRateLimitWithStartsNoGoroutines(t *testing.T) {
	before := runtime.NumGoroutine()
	for i := range 200 {
		h := RateLimitWith(RateOptions{Name: strconv.Itoa(i), Limit: 1, Store: &fakeStore{}})(okHandler)
		hit(h, "1.1.1.1:1")
		hit(RateLimit(1, time.Second, nil)(okHandler), "1.1.1.1:1")
	}
	time.Sleep(50 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Fatalf("goroutines grew from %d to %d", before, after)
	}
}

func redisClient(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	return redis.New(redis.Options{Addr: addr})
}

// Two app instances share one limit through Redis, and concurrent hits are
// counted exactly (INCR and expiry are one atomic step).
func TestRedisRateStoreSharedAndAtomic(t *testing.T) {
	c := redisClient(t)
	prefix := fmt.Sprintf("test%d", time.Now().UnixNano())
	opt := RateOptions{Name: "api", Limit: 10, Window: 5 * time.Second, Store: RedisRateStore(c, prefix)}
	one, two := RateLimitWith(opt)(okHandler), RateLimitWith(opt)(okHandler)
	var passed atomic.Int64
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := one
			if i%2 == 1 {
				h = two
			}
			if w := hit(h, "10.0.0.1:1"); w.Code == 200 {
				passed.Add(1)
			} else if w.Code != 429 {
				t.Errorf("status %d", w.Code)
			}
		}()
	}
	wg.Wait()
	if passed.Load() != 10 {
		t.Fatalf("%d requests passed across two servers, want exactly 10", passed.Load())
	}
	w := hit(one, "10.0.0.1:1")
	ra, _ := strconv.Atoi(w.Header().Get("Retry-After"))
	if w.Code != 429 || ra < 1 || ra > 5 {
		t.Fatalf("Retry-After %q", w.Header().Get("Retry-After"))
	}
	// Every key carries an expiry.
	keys, err := c.Do(context.Background(), "KEYS", prefix+":rl:*")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys.([]any) {
		ttl, _ := c.Do(context.Background(), "PTTL", k.(string))
		if n, _ := ttl.(int64); n <= 0 || n > 5000 {
			t.Fatalf("key %v has ttl %v", k, ttl)
		}
	}
	// After the window the client is allowed again.
	short := RateLimitWith(RateOptions{Name: "short", Limit: 1, Window: 300 * time.Millisecond, Store: RedisRateStore(c, prefix)})(okHandler)
	hit(short, "10.0.0.2:1")
	if w := hit(short, "10.0.0.2:1"); w.Code != 429 {
		t.Fatalf("second hit in window: %d", w.Code)
	}
	time.Sleep(400 * time.Millisecond)
	if w := hit(short, "10.0.0.2:1"); w.Code != 200 {
		t.Fatalf("after the window: %d", w.Code)
	}
}

// A Redis that does not answer fails within the timeout, with the chosen policy.
func TestRedisRateStoreDown(t *testing.T) {
	c := redis.New(redis.Options{Addr: "127.0.0.1:1", Timeout: time.Second})
	h := RateLimitWith(RateOptions{Name: "x", Limit: 5, Store: RedisRateStore(c, ""), Timeout: 100 * time.Millisecond})(okHandler)
	start := time.Now()
	if w := hit(h, "1.1.1.1:1"); w.Code != 503 {
		t.Fatalf("status %d", w.Code)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
}

func TestRateStoresForgetOnClear(t *testing.T) {
	stores := map[string]RateStore{"memory": MemoryRateStore()}
	if os.Getenv("REDIS_ADDR") != "" {
		stores["redis"] = RedisRateStore(redisClient(t), fmt.Sprintf("clear%d", time.Now().UnixNano()))
	}
	ctx := context.Background()
	for name, s := range stores {
		count := func(key string) int64 {
			n, reset, err := s.Hit(ctx, key, time.Minute)
			if err != nil || reset <= 0 || reset > time.Minute {
				t.Fatalf("%s: reset %v, %v", name, reset, err)
			}
			return n
		}
		count("a")
		count("b")
		if n := count("a"); n != 2 {
			t.Errorf("%s: %d, want 2", name, n)
		}
		if err := s.(RateClearer).Clear(ctx, "a", time.Minute); err != nil {
			t.Fatal(err)
		}
		if a, b := count("a"), count("b"); a != 1 || b != 2 {
			t.Errorf("%s: after Clear a is %d and b is %d, want 1 and 2", name, a, b)
		}
	}
}

// A flood of made-up keys must not grow without end, and must never remove a
// counter that is still running (that would reset somebody's limit).
func TestMemoryRateStoreKeepsActiveCounters(t *testing.T) {
	m := MemoryRateStore().(*memoryRate)
	m.max = 100
	ctx := context.Background()
	for range 5 {
		m.Hit(ctx, "victim", time.Hour)
	}
	var most int64
	for i := range 10_000 {
		n, _, _ := m.Hit(ctx, strconv.Itoa(i), time.Hour)
		most = max(most, n)
	}
	if n, _, _ := m.Hit(ctx, "victim", time.Hour); n != 6 {
		t.Errorf("the victim's counter is %d after the flood, want 6", n)
	}
	if len(m.keys) != 100 || len(m.overflow) > overflowBuckets {
		t.Errorf("%d keys and %d overflow counters kept", len(m.keys), len(m.overflow))
	}
	if most < 10 {
		t.Errorf("new keys over capacity must share counters (and so be limited), highest count %d", most)
	}
	// Clear of a new key must not reset a shared counter.
	before, _, _ := m.Hit(ctx, "late", time.Hour)
	_ = m.Clear(ctx, "late", time.Hour)
	if after, _, _ := m.Hit(ctx, "late", time.Hour); after != before+1 {
		t.Errorf("Clear reset a shared counter: %d then %d", before, after)
	}
}

// Expired counters free their place.
func TestMemoryRateStoreDropsExpired(t *testing.T) {
	m := MemoryRateStore().(*memoryRate)
	m.max = 2
	ctx := context.Background()
	m.Hit(ctx, "a", time.Millisecond)
	m.Hit(ctx, "b", time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	m.swept = time.Time{}
	if n, _, _ := m.Hit(ctx, "c", time.Hour); n != 1 || len(m.keys) != 1 {
		t.Errorf("count %d, %d keys", n, len(m.keys))
	}
}
