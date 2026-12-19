package whatsapp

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

type seen struct {
	path, auth string
	body       map[string]any
}

func TestWhatsApp(t *testing.T) {
	got := make(chan seen, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		got <- seen{r.URL.Path, r.Header.Get("Authorization"), m}
	}))
	defer srv.Close()
	API = srv.URL
	m := notify.Message{Phone: "+62 812 3456", Title: "Pesanan dikirim", Body: "Pesanan #12 diantar.", URL: "https://toko.test/orders/12"}
	if err := New("T", "123")(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	s := <-got
	text := s.body["text"].(map[string]any)["body"]
	if s.path != "/123/messages" || s.auth != "Bearer T" || s.body["to"] != "628123456" || s.body["messaging_product"] != "whatsapp" ||
		text != "Pesanan dikirim\nPesanan #12 diantar.\nhttps://toko.test/orders/12" {
		t.Fatalf("%+v", s)
	}
	t.Setenv("WHATSAPP_TOKEN", "T")
	t.Setenv("WHATSAPP_PHONE_ID", "123")
	t.Setenv("WHATSAPP_TEMPLATE", "pesanan")
	Register(nil)
	if err := notify.Via("whatsapp")(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if s := <-got; s.body["type"] != "template" || !strings.Contains(s.auth, "T") {
		t.Fatalf("%+v", s.body)
	}
	if err := New("", "")(context.Background(), m); err == nil {
		t.Fatal("missing settings must fail")
	}
	if err := New("T", "123")(context.Background(), notify.Message{Body: "x"}); err != nil {
		t.Fatal("no phone must be skipped")
	}
}
