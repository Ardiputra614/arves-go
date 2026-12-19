package telegram

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/notify"
)

// TestLive sends a real message. It runs only when TELEGRAM_TEST_TOKEN and
// TELEGRAM_TEST_CHAT are set; docs/uji-layanan.md explains how to get them.
func TestLive(t *testing.T) {
	token, chat := os.Getenv("TELEGRAM_TEST_TOKEN"), os.Getenv("TELEGRAM_TEST_CHAT")
	if token == "" || chat == "" {
		t.Skip("TELEGRAM_TEST_TOKEN or TELEGRAM_TEST_CHAT not set; see docs/uji-layanan.md")
	}
	API = "https://api.telegram.org"
	err := New(token)(context.Background(), notify.Message{
		TelegramChat: chat, Title: "Tes ARVES GO",
		Body: "Kalau pesan ini sampai, paket telegram bekerja. " + time.Now().Format("15:04:05"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("sent; check the chat")
}
