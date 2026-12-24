package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTailwindAsset(t *testing.T) {
	cases := map[[2]string]string{
		{"linux", "amd64"}:   "tailwindcss-linux-x64",
		{"darwin", "arm64"}:  "tailwindcss-macos-arm64",
		{"windows", "amd64"}: "tailwindcss-windows-x64.exe",
		{"freebsd", "amd64"}: "",
	}
	for in, want := range cases {
		if got := tailwindAsset(in[0], in[1]); got != want {
			t.Errorf("%v: got %q want %q", in, got, want)
		}
		if want != "" {
			if _, ok := tailwindSums[want]; !ok {
				t.Errorf("no checksum entry for %s", want)
			}
		}
	}
}

// TestTailwindPins downloads every pinned Tailwind program and checks its
// SHA-256. It needs the internet, so it runs only with ARVES_TAILWIND_NET=1
// (the CI "tailwind" job). A mismatch prints the real sum.
func TestTailwindPins(t *testing.T) {
	if os.Getenv("ARVES_TAILWIND_NET") != "1" {
		t.Skip("set ARVES_TAILWIND_NET=1 to download and check the Tailwind programs")
	}
	dir := t.TempDir()
	// The release also lists its own checksums; the pins must agree with it.
	sums := filepath.Join(dir, "sha256sums.txt")
	if err := download("https://github.com/tailwindlabs/tailwindcss/releases/download/"+tailwindVersion+"/sha256sums.txt", sums); err == nil {
		b, _ := os.ReadFile(sums)
		for asset, want := range tailwindSums {
			if !strings.Contains(string(b), want+"  ./"+asset) && !strings.Contains(string(b), want+"  "+asset) {
				t.Errorf("%s: pinned sum is not in the release's sha256sums.txt", asset)
			}
		}
	} else {
		t.Logf("release has no sha256sums.txt: %v", err)
	}
	for asset, want := range tailwindSums {
		p := filepath.Join(dir, asset)
		url := "https://github.com/tailwindlabs/tailwindcss/releases/download/" + tailwindVersion + "/" + asset
		if err := download(url, p); err != nil {
			t.Errorf("%s: %v", asset, err)
			continue
		}
		if ok, got := fileSum(p, want); !ok {
			t.Errorf("PIN %q: %q,", asset, got)
		}
	}
}

// The katalog example ships a copy of the realtime client; keep them equal.
func TestArvesJSInSync(t *testing.T) {
	a, err1 := os.ReadFile("stubs/web/arves.js.tmpl")
	b, err2 := os.ReadFile("../../examples/katalog/public/js/arves.js")
	if err1 != nil || err2 != nil || string(a) != string(b) {
		t.Fatal("copy cmd/arves/stubs/web/arves.js.tmpl to examples/katalog/public/js/arves.js")
	}
}

func TestExpandOfficial(t *testing.T) {
	cases := map[string]string{
		"telegram":          "github.com/Ardiputra614/arves-go/packages/telegram",
		"whatsapp@v0.1.0":   "github.com/Ardiputra614/arves-go/packages/whatsapp@v0.1.0",
		"github.com/a/b@v1": "github.com/a/b@v1",
		"payment":           "github.com/Ardiputra614/arves-go/packages/payment",
		"panel":             "panel",
	}
	for in, want := range cases {
		if got := expand(in); got != want {
			t.Errorf("%s: got %s", in, got)
		}
	}
}
