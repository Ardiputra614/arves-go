package storage

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestS3Live talks to a real S3 service. It runs only when S3_TEST_BUCKET is
// set; docs/uji-layanan.md explains how to run it against AWS, R2 or MinIO.
// CI runs it against MinIO.
func TestS3Live(t *testing.T) {
	bucket := os.Getenv("S3_TEST_BUCKET")
	if bucket == "" {
		t.Skip("S3_TEST_BUCKET not set; see docs/uji-layanan.md")
	}
	d := S3{
		Endpoint: os.Getenv("S3_TEST_ENDPOINT"), Region: os.Getenv("S3_TEST_REGION"), Bucket: bucket,
		Key: os.Getenv("S3_TEST_KEY"), Secret: os.Getenv("S3_TEST_SECRET"), PathStyle: os.Getenv("S3_TEST_PATH_STYLE") == "1",
	}
	if os.Getenv("S3_TEST_CREATE_BUCKET") == "1" {
		if err := d.CreateBucket(); err != nil {
			t.Fatal(err)
		}
		if err := d.CreateBucket(); err != nil {
			t.Fatal("creating it again must not fail:", err)
		}
	}
	prefix := "arves-test/" + time.Now().UTC().Format("20060102-150405") + "/"
	big := make([]byte, 6<<20) // bigger than one network buffer, with every byte value
	if _, err := rand.Read(big); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		prefix + "halo.txt":                []byte("halo dari ARVES GO"),
		prefix + "foto produk/kopi #1.jpg": {0xff, 0xd8, 0xff, 0xe0},
		prefix + "besar.bin":               big,
	}
	for name, want := range files {
		if err := d.Put(name, bytes.NewReader(want)); err != nil {
			t.Fatalf("put %s: %v", name, err)
		}
		t.Cleanup(func() { _ = d.Delete(name) })
		if !d.Exists(name) {
			t.Fatalf("%s should exist", name)
		}
		f, err := d.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(f)
		f.Close()
		if !bytes.Equal(got, want) {
			t.Fatalf("%s came back with %d bytes, want %d", name, len(got), len(want))
		}
	}
	listed := map[string]int64{}
	if err := d.List(prefix, func(name string, size int64) error { listed[name] = size; return nil }); err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != len(files) {
		t.Fatalf("list: %v", listed)
	}
	for name, want := range files {
		if listed[name] != int64(len(want)) {
			t.Fatalf("list: %s is %d bytes, want %d", name, listed[name], len(want))
		}
	}
	// A signed link works without the key, and only until it expires.
	link, err := d.Presign(prefix+"halo.txt", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(link) // #nosec G107 -- the test's own signed link
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(body) != "halo dari ARVES GO" {
		t.Fatalf("signed link: %d %s", res.StatusCode, body)
	}
	bad := strings.Replace(link, "X-Amz-Signature=", "X-Amz-Signature=0", 1)
	if res, err := http.Get(bad); err == nil { // #nosec G107
		res.Body.Close()
		if res.StatusCode == 200 {
			t.Fatal("a changed signature must be refused")
		}
	}
	if err := d.Delete(prefix + "halo.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Open(prefix + "halo.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted file: %v", err)
	}
	wrong := d
	wrong.Secret = "salah"
	if err := wrong.Put(prefix+"x.txt", strings.NewReader("x")); err == nil {
		t.Fatal("a wrong secret must be refused")
	}
	t.Logf("S3 at %q bucket %q: put, open, list, signed link, delete all work", d.Endpoint, bucket)
}
