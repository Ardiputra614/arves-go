package backup

import (
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gz(t *testing.T, name, body string) string {
	p := filepath.Join(t.TempDir(), name)
	f, _ := os.Create(p)
	w := gzip.NewWriter(f)
	w.Write([]byte(body))
	w.Close()
	f.Close()
	return p
}

func TestVerify(t *testing.T) {
	if err := Verify(gz(t, "a_1.sqlite.gz", "SQLite format 3\x00"+strings.Repeat("x", 5000))); err != nil {
		t.Fatalf("good sqlite: %v", err)
	}
	if err := Verify(gz(t, "a_1.sqlite.gz", "hello")); err == nil {
		t.Fatal("bad sqlite passed")
	}
	if err := Verify(gz(t, "a_1.sql.gz", "-- MySQL dump 10.13\nINSERT ...\n-- Dump completed on 2026-12-19\n")); err != nil {
		t.Fatalf("good mysql: %v", err)
	}
	if err := Verify(gz(t, "a_1.sql.gz", "-- MySQL dump 10.13\nINSERT ...")); err == nil {
		t.Fatal("cut mysql dump passed")
	}
	if err := Verify(gz(t, "a_1.pgdump.gz", "PGDMP\x01")); err != nil {
		t.Fatalf("good pg: %v", err)
	}
	cut := gz(t, "a_1.sqlite.gz", "SQLite format 3\x00"+strings.Repeat("y", 100000))
	b, _ := os.ReadFile(cut)
	os.WriteFile(cut, b[:len(b)/2], 0o600)
	if err := Verify(cut); err == nil {
		t.Fatal("truncated gzip passed")
	}
}
