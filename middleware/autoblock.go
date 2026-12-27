package middleware

import (
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// AutoBlockOptions changes AutoBlock. The zero value is fine for most apps.
type AutoBlockOptions struct {
	Limit  int           // refused requests (401, 403, 404) per client per Window; default 100
	Window time.Duration // default 10 minutes
	Block  time.Duration // how long the client is turned away; default 15 minutes
	Log    *slog.Logger  // where blocks are reported; default slog.Default()
}

// autoBlockClients caps the memory used.
const autoBlockClients = 10_000

type offender struct {
	n              int
	since, blocked time.Time
}

// AutoBlock turns away for a while a client that keeps being refused, which
// is what scanning for hidden pages and guessing tokens looks like. It counts
// 401, 403 and 404 answers per IP address (per /64 for IPv6) on this server.
// Loopback is never blocked, so a proxy that hides visitors' addresses cannot
// get everybody blocked at once; behind a proxy on another machine, set
// TrustProxies first. It is an extra layer, not a replacement for rate
// limits: when it already follows 10,000 clients, new ones are not followed.
func AutoBlock(o AutoBlockOptions) func(http.Handler) http.Handler {
	if o.Limit <= 0 {
		o.Limit = 100
	}
	if o.Window <= 0 {
		o.Window = 10 * time.Minute
	}
	if o.Block <= 0 {
		o.Block = 15 * time.Minute
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	var mu sync.Mutex
	var swept time.Time
	seen := map[string]*offender{}
	count := func(key string) (blockedNow bool) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		c := seen[key]
		if c == nil {
			if len(seen) >= autoBlockClients && now.Sub(swept) > time.Second {
				swept = now
				for k, v := range seen {
					if now.Sub(v.since) > o.Window && now.After(v.blocked) {
						delete(seen, k)
					}
				}
			}
			if len(seen) >= autoBlockClients {
				return false
			}
			c = &offender{since: now}
			seen[key] = c
		}
		if now.Sub(c.since) > o.Window {
			c.n, c.since = 0, now
		}
		if c.n++; c.n == o.Limit {
			c.blocked = now.Add(o.Block)
			c.n, c.since = 0, now
			return true
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ip := net.ParseIP(ClientIP(r)); ip != nil && ip.IsLoopback() {
				next.ServeHTTP(w, r)
				return
			}
			key := ClientKey(r)
			mu.Lock()
			var wait time.Duration
			if c := seen[key]; c != nil {
				wait = time.Until(c.blocked)
			}
			mu.Unlock()
			if wait > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
				http.Error(w, "429 too many refused requests, try again later", http.StatusTooManyRequests)
				return
			}
			rec := &recorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)
			switch rec.status {
			case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
				if count(key) {
					o.Log.Warn("client blocked after too many refused requests", "client", key, "for", o.Block.String())
				}
			}
		})
	}
}
