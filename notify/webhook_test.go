package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type seen struct {
	path, auth string
	body       map[string]any
	req        *http.Request
	raw        []byte
}

func fake(t *testing.T, status int) (*httptest.Server, chan seen) {
	got := make(chan seen, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		got <- seen{r.URL.Path, r.Header.Get("Authorization"), m, r, raw}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"ok":false,"description":"chat not found"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

var msg = Message{Phone: "+62 812 3456", TelegramChat: "99", Title: "Pesanan dikirim", Body: "Pesanan #12 diantar.", URL: "/orders/12"}

func TestWebhook(t *testing.T) {
	srv, got := fake(t, 204)
	if err := Webhook(srv.URL, "rahasia")(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	s := <-got
	r := httptest.NewRequest("POST", "/", strings.NewReader(string(s.raw)))
	r.Header = s.req.Header
	body, err := VerifyWebhook(r, "rahasia", 0)
	if err != nil || !strings.Contains(string(body), `"phone":"+62 812 3456"`) {
		t.Fatal(string(body), err)
	}
	r = httptest.NewRequest("POST", "/", strings.NewReader(string(s.raw)))
	r.Header = s.req.Header
	if _, err := VerifyWebhook(r, "salah", 0); err != ErrBadSignature {
		t.Fatal("wrong secret must fail")
	}
	r = httptest.NewRequest("POST", "/", strings.NewReader(string(s.raw)+" "))
	r.Header = s.req.Header
	if _, err := VerifyWebhook(r, "rahasia", 0); err != ErrBadSignature {
		t.Fatal("changed body must fail")
	}
	old := s.req.Header.Clone()
	old.Set("X-Arves-Timestamp", "1700000000")
	r = httptest.NewRequest("POST", "/", strings.NewReader(string(s.raw)))
	r.Header = old
	if _, err := VerifyWebhook(r, "rahasia", time.Minute); err != ErrBadSignature {
		t.Fatal("old request must fail")
	}
}

func TestTextAndPostJSON(t *testing.T) {
	m := msg
	if Text(m) != "Pesanan dikirim\nPesanan #12 diantar." {
		t.Fatal(Text(m))
	}
	m.URL = "https://toko.test/o/12"
	if !strings.HasSuffix(Text(m), "\nhttps://toko.test/o/12") {
		t.Fatal(Text(m))
	}
	srv, got := fake(t, 400)
	err := PostJSON(context.Background(), srv.URL+"/botSECRET/send", map[string]string{"a": "b"}, nil)
	<-got
	if err == nil || !strings.Contains(err.Error(), "400") || strings.Contains(err.Error(), "SECRET") {
		t.Fatal(err)
	}
	if err := PostJSON(context.Background(), "http://127.0.0.1:1/botSECRET", nil, nil); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatal("network errors must not show the path either:", err)
	}
}

func TestVia(t *testing.T) {
	if err := Via("pigeon")(context.Background(), msg); err == nil || !strings.Contains(err.Error(), "ARV-NTF-001") {
		t.Fatal(err)
	}
	var got string
	Extend("pigeon", func(_ context.Context, m Message) error { got = m.Title; return nil })
	if err := Via("pigeon")(context.Background(), msg); err != nil || got != "Pesanan dikirim" {
		t.Fatal(err, got)
	}
}
