package foundation

import (
	"log/slog"
	"net"
	"net/http"
	"strings"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/errs"
)

// checkProxies refuses, in production, a TRUSTED_PROXIES that believes
// everybody: any visitor could then choose their own IP address and walk past
// the rate limits.
func checkProxies(cfg config.App, list string, log *slog.Logger) error {
	for _, c := range strings.Split(list, ",") {
		c = strings.TrimSpace(c)
		if c == "" || net.ParseIP(c) != nil {
			continue
		}
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			log.Warn("TRUSTED_PROXIES: not an IP address or network, ignored", "entry", c)
			continue
		}
		if ones, _ := n.Mask.Size(); ones < 8 && cfg.IsProduction() {
			return errs.New("ARV-CFG-009", c)
		}
	}
	return nil
}

// hsts changes the Strict-Transport-Security header of production by HSTS:
// "host" leaves subdomains out (for a domain where some still use http),
// "off" sends none. Empty covers the domain and all subdomains.
func hsts(cfg config.App, log *slog.Logger) func(http.Handler) http.Handler {
	mode := strings.ToLower(config.Env("HSTS", ""))
	if mode != "" && mode != "host" && mode != "off" && mode != "subdomains" {
		log.Warn("HSTS must be subdomains, host or off; using subdomains", "value", mode)
	}
	return func(next http.Handler) http.Handler {
		if !cfg.IsProduction() || mode != "host" && mode != "off" {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if mode == "off" {
				w.Header().Del("Strict-Transport-Security")
			} else {
				w.Header().Set("Strict-Transport-Security", "max-age=63072000")
			}
			next.ServeHTTP(w, r)
		})
	}
}
