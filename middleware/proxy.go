package middleware

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
)

// TrustProxies makes the visitor's address the request's RemoteAddr when the
// request comes through one of your own reverse proxies (Nginx, Caddy, a load
// balancer). Without it, every visitor behind the proxy looks like the proxy:
// one rate-limit bucket for everybody, and the proxy's address in the device
// list.
//
// Only a direct peer inside cidrs is believed. Its X-Forwarded-For is read
// from the right, skipping addresses that are also trusted proxies, so a
// visitor cannot pick their own address by sending the header themselves.
// With no X-Forwarded-For, X-Real-IP is used. foundation installs this with
// TRUSTED_PROXIES (default: this machine only, 127.0.0.1 and ::1).
func TrustProxies(cidrs ...string) func(http.Handler) http.Handler {
	var nets []*net.IPNet
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if !strings.Contains(c, "/") {
			if ip := net.ParseIP(c); ip != nil && ip.To4() != nil {
				c += "/32"
			} else {
				c += "/128"
			}
		}
		if _, n, err := net.ParseCIDR(c); err == nil {
			nets = append(nets, n)
		}
	}
	trusted := func(s string) bool {
		ip := net.ParseIP(strings.TrimSpace(s))
		if ip == nil {
			return false
		}
		for _, n := range nets {
			if n.Contains(ip) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		if len(nets) == 0 {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if peer := ClientIP(r); trusted(peer) {
				client := forwardedClient(r, trusted)
				https := strings.EqualFold(strings.TrimSpace(firstValue(r.Header.Get("X-Forwarded-Proto"))), "https")
				if client != "" || https {
					r2 := r.Clone(r.Context())
					if client != "" {
						r2.RemoteAddr = net.JoinHostPort(client, "0")
					}
					if https {
						r2 = r2.WithContext(context.WithValue(r2.Context(), httpsKey{}, true))
					}
					r = r2
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

type httpsKey struct{}

// IsHTTPS reports whether the visitor reached the site over HTTPS: either
// TLS ends in this app, or a trusted proxy (TrustProxies) said so with
// X-Forwarded-Proto. Use it to mark cookies Secure.
func IsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	v, _ := r.Context().Value(httpsKey{}).(bool)
	return v
}

func firstValue(s string) string {
	v, _, _ := strings.Cut(s, ",")
	return v
}

// forwardedClient walks X-Forwarded-For from the right and returns the first
// address that is not a trusted proxy.
func forwardedClient(r *http.Request, trusted func(string) bool) string {
	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		for _, p := range strings.Split(h, ",") {
			if p = strings.TrimSpace(p); p != "" {
				hops = append(hops, p)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(hops[i])
		if ip == nil {
			return "" // a broken list: trust none of it
		}
		if !trusted(hops[i]) {
			return ip.String()
		}
	}
	if len(hops) > 0 {
		return net.ParseIP(hops[0]).String() // every hop is ours: the first one sent it
	}
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
		return ip.String()
	}
	return ""
}

// metricsAllowed checks a metrics or health detail request: the bearer token
// when one is set, otherwise a client on this machine.
func metricsAllowed(r *http.Request, token string) bool {
	if token != "" {
		h := r.Header.Get("Authorization")
		return len(h) > 7 && strings.EqualFold(h[:7], "bearer ") &&
			subtle.ConstantTimeCompare([]byte(strings.TrimSpace(h[7:])), []byte(token)) == 1
	}
	// Without a token a request that came through a proxy is refused, also
	// when the address looks local.
	for _, h := range []string{"X-Forwarded-For", "X-Real-IP", "Forwarded", "X-Forwarded-Host"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	ip := net.ParseIP(ClientIP(r))
	return ip != nil && ip.IsLoopback()
}
