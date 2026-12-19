package storage

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The example from AWS' own Signature Version 4 documentation.
var aws = S3{
	Region: "us-east-1", Bucket: "examplebucket", Endpoint: "https://s3.amazonaws.com",
	Key: "AKIAIOSFODNN7EXAMPLE", Secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
	now: func() time.Time { return time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC) },
}

func TestS3SignatureMatchesAWS(t *testing.T) {
	u, _ := aws.object("test.txt")
	if u.String() != "https://examplebucket.s3.amazonaws.com/test.txt" {
		t.Fatal(u)
	}
	sig, signed, _ := aws.signature("GET", u, "", map[string]string{
		"host": u.Host, "range": "bytes=0-9", "x-amz-content-sha256": emptySHA, "x-amz-date": "20130524T000000Z",
	}, emptySHA, aws.now())
	if signed != "host;range;x-amz-content-sha256;x-amz-date" || sig != "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41" {
		t.Fatalf("signature %s %s", signed, sig)
	}
	link, _ := aws.Presign("test.txt", 24*time.Hour)
	if !strings.HasSuffix(link, "X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404") {
		t.Fatal(link)
	}
}

func TestS3Names(t *testing.T) {
	for _, bad := range []string{"../x", "a/../../b", "", "/"} {
		if _, err := aws.object(bad); err != ErrBadName {
			t.Errorf("%q must be refused", bad)
		}
	}
	u, _ := aws.object("foto produk/kopi #1.jpg")
	if u.String() != "https://examplebucket.s3.amazonaws.com/foto%20produk/kopi%20%231.jpg" {
		t.Fatal(u)
	}
	ps := S3{Endpoint: "http://127.0.0.1:9000", Bucket: "b", PathStyle: true}
	if u, _ := ps.object("a.txt"); u.String() != "http://127.0.0.1:9000/b/a.txt" {
		t.Fatal(u)
	}
	if got := (S3{BaseURL: "https://cdn.test/", Bucket: "b"}).URL("a b.png"); got != "https://cdn.test/a%20b.png" {
		t.Fatal(got)
	}
}

// fakeS3 keeps objects in memory and checks each request is signed.
func fakeS3(t *testing.T) *httptest.Server {
	var mu sync.Mutex
	objects := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=K/") || r.Header.Get("X-Amz-Date") == "" {
			w.WriteHeader(403)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "PUT":
			b, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = b
		case "GET", "HEAD":
			b, ok := objects[r.URL.Path]
			if !ok {
				w.WriteHeader(404)
				return
			}
			_, _ = w.Write(b)
		case "DELETE":
			delete(objects, r.URL.Path)
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestS3RoundTrip(t *testing.T) {
	var d Disk = S3{Endpoint: fakeS3(t).URL, Bucket: "toko", PathStyle: true, Key: "K", Secret: "S"}
	if err := d.Put("struk/1.txt", strings.NewReader("halo")); err != nil {
		t.Fatal(err)
	}
	if !d.Exists("struk/1.txt") || d.Exists("struk/2.txt") {
		t.Fatal("exists")
	}
	f, err := d.Open("struk/1.txt")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "halo" {
		t.Fatal(string(b))
	}
	if err := d.Delete("struk/1.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Open("struk/1.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if !strings.Contains(d.URL("a.txt"), "X-Amz-Signature=") {
		t.Fatal("a private bucket needs a signed link")
	}
}
