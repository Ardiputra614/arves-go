package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// serve builds and runs the app, and rebuilds it when a .go, .html, .css,
// .js or .env file changes.
func serve() error {
	if _, err := projectModule(); err != nil {
		return err
	}
	bin := filepath.Join(".arves", "app")
	if os.PathSeparator == '\\' {
		bin += ".exe"
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	var child *exec.Cmd
	start := func() {
		fmt.Println("arves: building...")
		b := exec.Command("go", "build", "-o", bin, ".")
		b.Stdout, b.Stderr = os.Stdout, os.Stderr
		if err := b.Run(); err != nil {
			fmt.Println("arves: build failed, waiting for changes")
			return
		}
		child = exec.Command(bin)
		child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			fmt.Println("arves:", err)
			child = nil
		}
	}
	kill := func() {
		if child != nil && child.Process != nil {
			child.Process.Signal(os.Interrupt)
			done := make(chan struct{})
			go func() { child.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				child.Process.Kill()
			}
			child = nil
		}
	}

	var css *exec.Cmd
	if usesTailwind() {
		if c, err := tailwindWatch(); err != nil {
			fmt.Println("arves: Tailwind is not running:", err)
		} else {
			css = c
			fmt.Println("arves: Tailwind CSS watching", tailwindSource)
		}
	}
	defer func() {
		if css != nil && css.Process != nil {
			css.Process.Kill()
		}
	}()
	last := snapshot()
	start()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			kill()
			return nil
		case <-tick.C:
			now := snapshot()
			if changed(last, now) {
				last = now
				fmt.Println("arves: change found, restarting")
				kill()
				start()
			}
		}
	}
}

var watched = map[string]bool{".go": true, ".html": true, ".css": true, ".js": true, ".env": true, ".mod": true}

func snapshot() map[string]time.Time {
	out := map[string]time.Time{}
	filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			n := d.Name()
			if p != "." && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "data" || n == "storage") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(p)
		if d.Name() == ".env" {
			ext = ".env"
		}
		if watched[ext] {
			if info, err := d.Info(); err == nil {
				out[p] = info.ModTime()
			}
		}
		return nil
	})
	return out
}

func changed(a, b map[string]time.Time) bool {
	if len(a) != len(b) {
		return true
	}
	for k, v := range b {
		if !a[k].Equal(v) {
			return true
		}
	}
	return false
}
