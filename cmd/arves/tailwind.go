package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/errs"
)

// Tailwind CSS runs as its official standalone program, so no Node or npm is
// needed. The version is pinned and each download is checked against the
// SHA-256 below before it is used.
const tailwindVersion = "v4.3.5"

var tailwindSums = map[string]string{
	"tailwindcss-linux-x64":       "",
	"tailwindcss-linux-arm64":     "",
	"tailwindcss-macos-x64":       "",
	"tailwindcss-macos-arm64":     "",
	"tailwindcss-windows-x64.exe": "",
}

const tailwindSource = "resources/css/app.css"

func tailwindAsset(goos, goarch string) string {
	os := map[string]string{"linux": "linux", "darwin": "macos", "windows": "windows"}[goos]
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[goarch]
	if os == "" || arch == "" {
		return ""
	}
	name := "tailwindcss-" + os + "-" + arch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// usesTailwind reports whether the project has a Tailwind source file.
func usesTailwind() bool {
	b, err := os.ReadFile(tailwindSource)
	return err == nil && strings.Contains(string(b), `@import "tailwindcss"`)
}

// tailwindBin returns the Tailwind program, downloading and checking it once
// into ~/.arves/bin. ARVES_TAILWIND points to your own copy instead.
func tailwindBin() (string, error) {
	if p := os.Getenv("ARVES_TAILWIND"); p != "" {
		return p, nil
	}
	asset := tailwindAsset(runtime.GOOS, runtime.GOARCH)
	sum := tailwindSums[asset]
	if asset == "" || sum == "" {
		return "", errs.New("ARV-CSS-001", runtime.GOOS+"/"+runtime.GOARCH)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".arves", "bin")
	bin := filepath.Join(dir, strings.Replace(asset, "tailwindcss", "tailwindcss-"+tailwindVersion, 1))
	if ok, _ := fileSum(bin, sum); ok {
		return bin, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	url := "https://github.com/tailwindlabs/tailwindcss/releases/download/" + tailwindVersion + "/" + asset
	fmt.Println("arves: downloading Tailwind CSS", tailwindVersion)
	if err := download(url, bin+".part"); err != nil {
		return "", errs.New("ARV-CSS-002", url).Wrap(err)
	}
	if ok, got := fileSum(bin+".part", sum); !ok {
		os.Remove(bin + ".part")
		return "", errs.New("ARV-CSS-003", asset, got)
	}
	if err := os.Chmod(bin+".part", 0o755); err != nil {
		return "", err
	}
	return bin, os.Rename(bin+".part", bin)
}

func download(url, to string) error {
	c := &http.Client{Timeout: 5 * time.Minute}
	res, err := c.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(res.Body, 300<<20)); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func fileSum(path, want string) (bool, string) {
	f, err := os.Open(path)
	if err != nil {
		return false, ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, ""
	}
	got := hex.EncodeToString(h.Sum(nil))
	return got == want, got
}

// tailwindBuild writes public/app.css once, minified.
func tailwindBuild() error {
	bin, err := tailwindBin()
	if err != nil {
		return err
	}
	c := exec.Command(bin, "-i", tailwindSource, "-o", filepath.Join("public", "app.css"), "--minify")
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

// tailwindWatch keeps public/app.css up to date while arves serve runs.
func tailwindWatch() (*exec.Cmd, error) {
	bin, err := tailwindBin()
	if err != nil {
		return nil, err
	}
	c := exec.Command(bin, "-i", tailwindSource, "-o", filepath.Join("public", "app.css"), "--watch=always")
	c.Stdout, c.Stderr = io.Discard, os.Stderr
	return c, c.Start()
}

// installTailwind adds resources/css/app.css to a project made with
// --no-tailwind and builds public/app.css from it.
func installTailwind() error {
	if apiProject() {
		return errs.New("ARV-CSS-004")
	}
	if err := writeStub(tailwindSource, "web/tailwind.css.tmpl", nil); err != nil {
		return err
	}
	fmt.Println("Created", tailwindSource)
	if err := tailwindBuild(); err != nil {
		fmt.Println("arves: could not run Tailwind yet:", err)
		fmt.Println("arves: public/app.css stays as it is; arves serve and arves build will try again")
		return nil
	}
	fmt.Println("Built public/app.css")
	return nil
}
