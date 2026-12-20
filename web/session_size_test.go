package web

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/secure"
)

func TestOversizedSessionKeepsOldCookie(t *testing.T) {
	keys, err := secure.NewKeyring("base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", "")
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)

	h := Sessions(keys, SessionOptions{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SessionFrom(r.Context()).Put("big", strings.Repeat("x", len(r.URL.Query().Get("n"))))
		w.Write([]byte("ok"))
	}))
	call := func(n int) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/?n="+strings.Repeat("a", n), nil))
		return w
	}
	if w := call(10); len(w.Result().Cookies()) != 1 {
		t.Fatal("small session must set its cookie")
	}
	w := call(6000)
	for _, c := range w.Result().Cookies() {
		if len(c.Value) > maxCookieBytes {
			t.Fatalf("set a %d-byte cookie the browser will drop", len(c.Value))
		}
	}
	if !strings.Contains(logs.String(), "session too large") {
		t.Fatal("no log line for the oversized session")
	}
}
