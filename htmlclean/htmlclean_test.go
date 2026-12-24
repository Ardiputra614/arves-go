package htmlclean

import (
	"strings"
	"testing"
)

func TestDangerousHTMLIsRemoved(t *testing.T) {
	p := Policy{Site: "https://toko.test"}
	for _, src := range []string{
		`<script>alert(1)</script>`, `<img src=x onerror=alert(1)>`, `<a href="javascript:alert(1)">x</a>`,
		`<a href="java&#10;script:alert(1)">x</a>`, `<svg><script>alert(1)</script></svg>`, `<iframe src="https://e.test"></iframe>`,
		`<math><mtext><table><mglyph><style><img src=x onerror=alert(1)>`, `<p style="background:url(javascript:alert(1))">x</p>`,
		`<noscript><p title="</noscript><img src=x onerror=alert(1)>">`, `<img src="data:image/svg+xml;base64,AAAA">`,
		`<form action="https://e.test"><input name=a></form>`, `<a href="vbscript:x">x</a>`, `<a href="//e.test">x</a>`, `<a href="/\e.test">x</a>`,
		`<xmp><img src=x onerror=alert(1)></xmp>`,
	} {
		got := strings.ToLower(string(p.HTML(src)))
		for _, bad := range []string{"<script", "onerror", "javascript:", "vbscript:", "<svg", "<iframe", "<style", "style=", "<form", "<input", "svg+xml", "e.test"} {
			if strings.Contains(got, bad) {
				t.Errorf("%q kept %q: %s", src, bad, got)
			}
		}
	}
}

func TestContentStays(t *testing.T) {
	p := Policy{
		Site:       "https://toko.test",
		Class:      func(c string) bool { return c == "note" },
		StyleClass: func(_, s string) []string { return map[bool][]string{true: {"center"}}[strings.Contains(s, "center")] },
	}
	for src, want := range map[string]string{
		`<h1>A</h1>`: `<h2>A</h2>`,
		`<p class="note evil" style="text-align:center">a <b>b</b></p>`: `<p class="note center">a <b>b</b></p>`,
		`<a href="https://lain.test/x" target="_blank">x</a>`:           `<a href="https://lain.test/x" target="_blank" rel="nofollow noopener noreferrer">x</a>`,
		`<a href="https://www.toko.test/x">x</a>`:                       `<a href="https://www.toko.test/x">x</a>`,
		`<img src="/a.png" width="10" height="9999999">`:                `<img src="/a.png" width="10" alt="" loading="lazy" decoding="async"/>`,
		`<font color=red>merah</font>`:                                  `merah`,
		`<table><tbody><tr><td colspan="2">1</td></tr></tbody></table>`: `<table><tbody><tr><td colspan="2">1</td></tr></tbody></table>`,
		``: ``,
	} {
		if got := string(p.HTML(src)); got != want {
			t.Errorf("%s\n got %s\nwant %s", src, got, want)
		}
	}
}

func TestText(t *testing.T) {
	if got := Text(`<h2>Judul</h2><p>isi <b>te</b>bal &amp; lain</p><script>x()</script>`, 0); got != "Judul isi tebal & lain" {
		t.Fatal(got)
	}
	if got := Text("<p>satu dua tiga empat</p>", 14); got != "satu dua tiga…" {
		t.Fatal(got)
	}
}
