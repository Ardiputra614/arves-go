package notify

import (
	"context"
	"os"
	"testing"
)

// TestWebhookLive sends a real signed request, for example to your own
// WhatsApp gateway. It runs only when NOTIFY_TEST_WEBHOOK_URL is set;
// docs/uji-layanan.md explains it.
func TestWebhookLive(t *testing.T) {
	url := os.Getenv("NOTIFY_TEST_WEBHOOK_URL")
	if url == "" {
		t.Skip("NOTIFY_TEST_WEBHOOK_URL not set; see docs/uji-layanan.md")
	}
	err := Webhook(url, os.Getenv("NOTIFY_TEST_WEBHOOK_SECRET"))(context.Background(), Message{
		Phone: os.Getenv("NOTIFY_TEST_PHONE"), Title: "Tes ARVES GO", Body: "Kalau ini sampai, webhook bekerja.",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("sent to", url)
}
