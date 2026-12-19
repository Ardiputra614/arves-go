package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/notify"
)

func TestTelegram(t *testing.T) {
	got := make(chan map[string]any, 2)
	paths := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		paths <- r.URL.Path
		got <- m
		if m["chat_id"] == "404" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"ok":false,"description":"chat not found"}`))
		}
	}))
	defer srv.Close()
	API = srv.URL
	msg := notify.Message{TelegramChat: "99", Title: "Pesanan dikirim", Body: "Pesanan #12 diantar.", URL: "/orders/12"}
	if err := New("TOKEN")(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if p, m := <-paths, <-got; p != "/botTOKEN/sendMessage" || m["chat_id"] != "99" || m["text"] != "Pesanan dikirim\nPesanan #12 diantar." {
		t.Fatal(p, m)
	}
	if err := New("TOKEN")(context.Background(), notify.Message{Body: "x"}); err != nil {
		t.Fatal("no chat id must be skipped:", err)
	}
	msg.TelegramChat = "404"
	err := New("TOKEN")(context.Background(), msg)
	<-paths
	<-got
	if err == nil || !strings.Contains(err.Error(), "chat not found") || strings.Contains(err.Error(), "TOKEN") {
		t.Fatal(err)
	}
	t.Setenv("TELEGRAM_BOT_TOKEN", "")
	Register(nil)
	msg.TelegramChat = "99"
	if err := notify.Via("telegram")(context.Background(), msg); err == nil || !strings.Contains(err.Error(), "TELEGRAM_BOT_TOKEN") {
		t.Fatal("Register must add the channel:", err)
	}
}
