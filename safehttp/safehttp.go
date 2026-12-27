// Package safehttp is an HTTP client for calling URLs that users give you,
// such as webhooks or link previews. It refuses private, loopback and cloud
// metadata addresses (SSRF), follows few redirects, and has timeouts.
package safehttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked means the address is private or not allowed.
var ErrBlocked = errors.New("safehttp: address is not allowed")

// ErrTooLarge means the answer is bigger than Options.MaxResponse.
var ErrTooLarge = errors.New("safehttp: the response is too large")

// Options changes the client.
type Options struct {
	Timeout      time.Duration // whole request; default 10s
	MaxRedirects int           // default 3
	AllowPrivate bool          // only for tests or trusted internal calls
	// AllowHosts are internal addresses that may be called although they are
	// private, written as the URL has them: "n8n.internal:5678" or
	// "10.0.0.5" (any port). Never fill it from user input.
	AllowHosts []string
	// MaxResponse caps a response body; reading past it fails with
	// ErrTooLarge. Default 10 MB, below zero for no limit.
	MaxResponse int64
}

// New returns a client that checks every address it connects to, after DNS,
// so a hostname that points to 127.0.0.1 is refused too.
func New(o Options) *http.Client {
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	if o.MaxRedirects == 0 {
		o.MaxRedirects = 3
	}
	if o.MaxResponse == 0 {
		o.MaxResponse = 10 << 20
	}
	trusted := &net.Dialer{Timeout: 5 * time.Second}
	d := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			if o.AllowPrivate {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || Blocked(ip) {
				return fmt.Errorf("%w: %s", ErrBlocked, host)
			}
			return nil
		},
	}
	tr := &http.Transport{
		Proxy: nil, // a proxy would bypass the address check
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, _, _ := net.SplitHostPort(address)
			for _, a := range o.AllowHosts {
				if strings.EqualFold(a, address) || strings.EqualFold(a, host) {
					return trusted.DialContext(ctx, network, address)
				}
			}
			return d.DialContext(ctx, network, address)
		},
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  10 * time.Second,
		MaxResponseHeaderBytes: 1 << 20,
		MaxIdleConns:           10,
		MaxConnsPerHost:        20,
		IdleConnTimeout:        30 * time.Second,
	}
	return &http.Client{
		Timeout:   o.Timeout,
		Transport: limited{tr, o.MaxResponse},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= o.MaxRedirects {
				return errors.New("safehttp: too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return ErrBlocked
			}
			if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme == "http" {
				return fmt.Errorf("%w: redirect from https to http", ErrBlocked)
			}
			return nil
		},
	}
}

// limited caps the size of response bodies.
type limited struct {
	next http.RoundTripper
	max  int64
}

func (l limited) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := l.next.RoundTrip(r)
	if err != nil || l.max < 0 {
		return res, err
	}
	res.Body = &capped{body: res.Body, left: l.max}
	return res, nil
}

type capped struct {
	body io.ReadCloser
	left int64
}

func (c *capped) Read(p []byte) (int, error) {
	if c.left < 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > c.left+1 {
		p = p[:c.left+1] // one byte more shows that there is too much
	}
	n, err := c.body.Read(p)
	if int64(n) > c.left {
		n = int(c.left)
		c.left = -1
		return n, ErrTooLarge
	}
	c.left -= int64(n)
	return n, err
}

func (c *capped) Close() error { return c.body.Close() }

// Blocked reports whether ip is private, loopback, link-local (which includes
// cloud metadata at 169.254.169.254), multicast, unspecified or reserved. An
// IPv6 address that carries an IPv4 one (NAT64, 6to4) is judged by the IPv4
// address inside, because the network turns it back into that address.
func Blocked(ip net.IP) bool {
	if v4 := embeddedV4(ip); v4 != nil {
		return blocked(v4)
	}
	return blocked(ip)
}

func blocked(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() || isCGNAT(ip) {
		return true
	}
	for _, n := range reserved {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// reserved holds ranges that are not on the public internet but that the
// net.IP helpers do not cover.
var reserved = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{
		"0.0.0.0/8",       // "this network"
		"192.0.0.0/24",    // IETF protocol assignments
		"192.0.2.0/24",    // documentation
		"198.18.0.0/15",   // benchmarking
		"198.51.100.0/24", // documentation
		"203.0.113.0/24",  // documentation
		"240.0.0.0/4",     // reserved, and broadcast
		"100::/64",        // discard
		"64:ff9b:1::/48",  // local-use NAT64
		"2001:db8::/32",   // documentation
		"2001::/32",       // Teredo, carries a hidden IPv4 address
		"192.88.99.0/24",  // old 6to4 relay
		"::/96",           // old IPv4-compatible form, such as ::127.0.0.1
		"fec0::/10",       // old site-local
	} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return out
}()

// embeddedV4 returns the IPv4 address inside a NAT64 (64:ff9b::/96) or 6to4
// (2002::/16) address, or nil. Local-use NAT64 (64:ff9b:1::/48) is blocked
// as a whole in reserved.
func embeddedV4(ip net.IP) net.IP {
	if ip.To4() != nil || len(ip) != net.IPv6len {
		return nil
	}
	switch {
	case ip[0] == 0x00 && ip[1] == 0x64 && ip[2] == 0xff && ip[3] == 0x9b && isZero(ip[4:12]):
		return net.IPv4(ip[12], ip[13], ip[14], ip[15])
	case ip[0] == 0x20 && ip[1] == 0x02:
		return net.IPv4(ip[2], ip[3], ip[4], ip[5])
	}
	return nil
}

func isZero(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return true
}

func isCGNAT(ip net.IP) bool {
	v4 := ip.To4()
	return v4 != nil && v4[0] == 100 && v4[1]&0xC0 == 64
}

// Get fetches a URL with a default safe client.
func Get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return New(Options{}).Do(req)
}
