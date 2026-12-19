package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The committed llms files must match the docs, or AI tools read old text.
func TestUpToDate(t *testing.T) {
	root := filepath.Join("..", "..")
	short, full, err := build(root)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"llms.txt": short, "llms-full.txt": full} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(got) != want {
			t.Errorf("%s is out of date: run go run ./internal/docsgen", name)
		}
	}
}

func TestAnchor(t *testing.T) {
	if got := anchor("CLI `arves` (tahap 3)"); got != "cli-arves-tahap-3" {
		t.Fatal(got)
	}
}
