package web

import (
	"net/url"
	"strings"
	"testing"
)

// FuzzLocalPath makes sure Redirect never lets a path leave the site.
func FuzzLocalPath(f *testing.F) {
	for _, s := range []string{"/ok", "//evil.com", "/\\evil", "https://x", "/a?b=//c", "\t//x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		if !isLocalPath(p) {
			return
		}
		u, err := url.Parse(p)
		if err != nil || u.Host != "" || u.Scheme != "" || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") {
			t.Fatalf("%q accepted", p)
		}
	})
}
