package wagateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/notify"
)

func gateway(t *testing.T) (*Client, *[]map[string]string) {
	t.Helper()
	var sent []map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer KEY" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		switch r.Method + " " + r.URL.RequestURI() {
		case "POST /api/messages":
			sent = append(sent, b)
			w.WriteHeader(202)
			_, _ = w.Write([]byte(`{"message":{"id":"m1","to":"` + b["to"] + `","status":"queued"},"duplicate":false}`))
		case "GET /api/messages?limit=5&status=failed":
			_, _ = w.Write([]byte(`{"messages":[{"id":"m0","content":{"text":"halo"}}]}`))
		case "GET /api/status":
			_, _ = w.Write([]byte(`{"whatsapp":{"state":"open","me":{"phone":"628111"},"pairingCode":null},"queue":{"pausedReason":null,"counts":{"sent":3}}}`))
		case "POST /api/pairing-code":
			_, _ = w.Write([]byte(`{"code":"` + b["phone"] + `"}`))
		case "POST /api/logout":
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":"no qr"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return &Client{URL: srv.URL, Key: "KEY"}, &sent
}

func TestClient(t *testing.T) {
	c, sent := gateway(t)
	ctx := context.Background()
	m, err := c.Send(ctx, "0812-345", "halo", strings.Repeat("r", 200))
	if err != nil || m.ID != "m1" || (*sent)[0]["to"] != "62812345" || len((*sent)[0]["ref"]) != 128 {
		t.Fatal(m, err, *sent)
	}
	if _, err := c.Send(ctx, "-", "halo", ""); !errors.Is(err, ErrPhone) {
		t.Fatal(err)
	}
	if s, err := c.Status(ctx); err != nil || s.WhatsApp.State != "open" || s.WhatsApp.Me.Phone != "628111" || s.Queue.Counts["sent"] != 3 {
		t.Fatal(s, err)
	}
	if ms, err := c.Messages(ctx, "failed", 5); err != nil || len(ms) != 1 || ms[0].Content.Text != "halo" {
		t.Fatal(ms, err)
	}
	if code, err := c.PairingCode(ctx, "0811"); err != nil || code != "62811" {
		t.Fatal(code, err)
	}
	if err := c.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.QR(ctx); !errors.Is(err, ErrNoQR) {
		t.Fatal(err)
	}
	if _, err := (&Client{URL: c.URL, Key: "SALAH"}).Status(ctx); err == nil || err.Error() != "wa-gateway answered 401: unauthorized" {
		t.Fatal(err)
	}
	if _, err := (&Client{}).Status(ctx); !errors.Is(err, ErrNotConfigured) {
		t.Fatal(err)
	}
}

func TestChannel(t *testing.T) {
	c, sent := gateway(t)
	t.Setenv("WA_GATEWAY_URL", c.URL+"/")
	t.Setenv("WA_GATEWAY_KEY", "KEY")
	Register(nil)
	msg := notify.Message{Phone: "0812", Title: "Pesanan dikirim", Body: "Pesanan #12 diantar."}
	if err := notify.Send(context.Background(), msg, notify.Via("wagateway")); err != nil {
		t.Fatal(err)
	}
	if err := notify.Send(context.Background(), notify.Message{Body: "x"}, notify.Via("wagateway")); err != nil {
		t.Fatal("no phone must be skipped:", err)
	}
	if len(*sent) != 1 || (*sent)[0]["text"] != "Pesanan dikirim\nPesanan #12 diantar." || (*sent)[0]["ref"] != "" {
		t.Fatal(*sent)
	}
}

func TestPhone(t *testing.T) {
	for in, want := range map[string]string{
		"0812-345":    "62812345",
		"812345":      "62812345",
		"+62 812 345": "62812345",
		"+60 12-345":  "6012345",
		"0060 12 345": "6012345",
		"-":           "",
	} {
		if got := Phone(in); got != want {
			t.Errorf("Phone(%q) = %q, want %q", in, got, want)
		}
	}
}
