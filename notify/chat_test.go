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

func TestTelegram(t *testing.T) {
	srv, got := fake(t, 200)
	TelegramAPI = srv.URL
	if err := Telegram("TOKEN")(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	s := <-got
	if s.path != "/botTOKEN/sendMessage" || s.body["chat_id"] != "99" || s.body["text"] != "Pesanan dikirim\nPesanan #12 diantar." {
		t.Fatalf("%+v", s)
	}
	if err := Telegram("TOKEN")(context.Background(), Message{Body: "x"}); err != nil {
		t.Fatal("no chat id must be skipped:", err)
	}
}

func TestWhatsApp(t *testing.T) {
	srv, got := fake(t, 200)
	WhatsAppAPI = srv.URL
	m := msg
	m.URL = "https://toko.test/orders/12"
	if err := WhatsApp("T", "123")(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	s := <-got
	text := s.body["text"].(map[string]any)["body"]
	if s.path != "/123/messages" || s.auth != "Bearer T" || s.body["to"] != "628123456" || s.body["messaging_product"] != "whatsapp" ||
		text != "Pesanan dikirim\nPesanan #12 diantar.\nhttps://toko.test/orders/12" {
		t.Fatalf("%+v", s)
	}
	if err := WhatsAppTemplate("T", "123", "pesanan", "id")(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if s := <-got; s.body["type"] != "template" {
		t.Fatalf("%+v", s.body)
	}
}

func TestChatError(t *testing.T) {
	srv, got := fake(t, 400)
	TelegramAPI = srv.URL
	err := Telegram("TOKEN")(context.Background(), msg)
	<-got
	if err == nil || !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), "chat not found") {
		t.Fatal(err)
	}
	if strings.Contains(err.Error(), "TOKEN") {
		t.Fatal("the error must not show the bot token")
	}
	TelegramAPI = "http://127.0.0.1:1" // nothing listens: a network error
	if err := Telegram("TOKEN")(context.Background(), msg); err == nil || strings.Contains(err.Error(), "TOKEN") {
		t.Fatal("network errors must not show the bot token either:", err)
	}
}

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
