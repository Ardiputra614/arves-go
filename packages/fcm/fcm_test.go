package fcm

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func account(t *testing.T) ([]byte, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "toko-uji", "client_email": "push@toko-uji.iam.gserviceaccount.com",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"token_uri":   "https://penyerang.example/token",
	})
	return b, key
}

// google pretends to be both Google servers and checks the signature.
func google(t *testing.T, key *rsa.PrivateKey) *[]map[string]any {
	t.Helper()
	sent := []map[string]any{}
	tokens := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokens++
			if tokens > 1 {
				t.Error("access token was not reused")
			}
			parts := strings.Split(r.FormValue("assertion"), ".")
			if len(parts) != 3 {
				t.Fatal("not a JWT")
			}
			sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
			sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
			if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
				t.Error("bad signature", err)
			}
			_, _ = io.WriteString(w, `{"access_token":"akses","expires_in":3600}`)
		case "/v1/projects/toko-uji/messages:send":
			if r.Header.Get("Authorization") != "Bearer akses" {
				t.Error("no access token")
			}
			var body struct {
				Message map[string]any `json:"message"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Message["token"] == "hilang" {
				w.WriteHeader(404)
				_, _ = io.WriteString(w, `{"error":{"details":[{"errorCode":"UNREGISTERED"}]}}`)
				return
			}
			sent = append(sent, body.Message)
			_, _ = io.WriteString(w, `{"name":"ok"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	oldToken, oldAPI := TokenURL, API
	TokenURL, API = srv.URL+"/token", srv.URL
	t.Cleanup(func() { TokenURL, API = oldToken, oldAPI })
	return &sent
}

func TestSend(t *testing.T) {
	raw, key := account(t)
	sent := google(t, key)
	c, err := New(raw)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.Check(ctx); err != nil {
		t.Fatal(err)
	}
	err = c.Send(ctx, "hp-1", Message{Title: "Pesanan baru", Body: "86 Diamonds", AndroidChannel: "pesanan", Data: map[string]string{"order_id": "TRX-1"}})
	if err != nil {
		t.Fatal(err)
	}
	m := (*sent)[0]
	android := m["android"].(map[string]any)
	if m["token"] != "hp-1" || android["priority"] != "HIGH" || android["notification"].(map[string]any)["channel_id"] != "pesanan" {
		t.Fatalf("message = %v", m)
	}
	if err := c.Send(ctx, "hilang", Message{Title: "x"}); !errors.Is(err, ErrUnregistered) {
		t.Fatal("want ErrUnregistered, got", err)
	}
}

func TestNewRefusesBadFiles(t *testing.T) {
	for _, raw := range []string{"", "{}", `{"type":"service_account","project_id":"../x","client_email":"a@b"}`,
		`{"type":"service_account","project_id":"toko-uji","client_email":"a@b","private_key":"rahasia"}`} {
		if _, err := New([]byte(raw)); err == nil {
			t.Errorf("%q accepted", raw)
		} else if strings.Contains(err.Error(), "rahasia") {
			t.Error("error leaks the key:", err)
		}
	}
}

func TestAndroidConfig(t *testing.T) {
	raw := []byte(`{"project_info":{"project_number":"123","project_id":"toko-uji"},"client":[
		{"client_info":{"mobilesdk_app_id":"1:123:android:abc","android_client_info":{"package_name":"com.toko.admin"}},"api_key":[{"current_key":"AIza-uji"}]}]}`)
	got, err := AndroidConfig(raw, "com.toko.admin")
	if err != nil || got != (Android{ProjectID: "toko-uji", SenderID: "123", AppID: "1:123:android:abc", APIKey: "AIza-uji"}) {
		t.Fatal(got, err)
	}
	if _, err := AndroidConfig(raw, "com.lain"); err == nil {
		t.Fatal("other package accepted")
	}
	if _, err := AndroidConfig([]byte("x"), "com.toko.admin"); err == nil {
		t.Fatal("junk accepted")
	}
}
