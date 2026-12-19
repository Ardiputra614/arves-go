package whatsapp

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/notify"
)

// TestLive sends a real message through the WhatsApp Cloud API. It runs only
// when WHATSAPP_TEST_TOKEN, WHATSAPP_TEST_PHONE_ID and WHATSAPP_TEST_TO are
// set; docs/uji-layanan.md explains how to get them. Free text only arrives
// within 24 hours after WHATSAPP_TEST_TO last wrote to your number; set
// WHATSAPP_TEST_TEMPLATE to test a template with two body variables instead.
func TestLive(t *testing.T) {
	token, id, to := os.Getenv("WHATSAPP_TEST_TOKEN"), os.Getenv("WHATSAPP_TEST_PHONE_ID"), os.Getenv("WHATSAPP_TEST_TO")
	if token == "" || id == "" || to == "" {
		t.Skip("WHATSAPP_TEST_TOKEN, WHATSAPP_TEST_PHONE_ID or WHATSAPP_TEST_TO not set; see docs/uji-layanan.md")
	}
	API = "https://graph.facebook.com/v26.0"
	ch := New(token, id)
	if tpl := os.Getenv("WHATSAPP_TEST_TEMPLATE"); tpl != "" {
		lang := os.Getenv("WHATSAPP_TEST_TEMPLATE_LANG")
		if lang == "" {
			lang = "id"
		}
		ch = Template(token, id, tpl, lang)
	}
	err := ch(context.Background(), notify.Message{
		Phone: to, Title: "Tes ARVES GO",
		Body: "Kalau pesan ini sampai, paket whatsapp bekerja. " + time.Now().Format("15:04:05"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("sent; check WhatsApp on", to)
}
