package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/secure"
)

func TestVerifyLink(t *testing.T) {
	keys, err := secure.NewKeyring("base64:"+strings.Repeat("A", 43)+"=", "")
	if err != nil {
		t.Fatal(err)
	}
	link := VerifyURL(keys, "https://toko.test/", 7, "Budi@Contoh.com", time.Hour)
	if !strings.HasPrefix(link, "https://toko.test/email/verify/7/") {
		t.Fatalf("link: %s", link)
	}
	req := func(u string) *http.Request { return httptest.NewRequest("GET", u, nil) }
	if !CheckVerifyLink(keys, req(link), 7, "budi@contoh.com") {
		t.Fatal("valid link refused")
	}
	if CheckVerifyLink(keys, req(link), 8, "budi@contoh.com") {
		t.Fatal("link accepted for another user")
	}
	if CheckVerifyLink(keys, req(link), 7, "baru@contoh.com") {
		t.Fatal("link still works after the email changed")
	}
	if CheckVerifyLink(keys, req(strings.Replace(link, "signature=", "signature=x", 1)), 7, "budi@contoh.com") {
		t.Fatal("tampered link accepted")
	}
	old := VerifyURL(keys, "https://toko.test", 7, "budi@contoh.com", -time.Minute)
	if CheckVerifyLink(keys, req(old), 7, "budi@contoh.com") {
		t.Fatal("expired link accepted")
	}
}
