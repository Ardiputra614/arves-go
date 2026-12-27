package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/safehttp"
)

// client sends PostJSON. The address comes from the app's settings, so an
// internal gateway is fine, but never link-local addresses (cloud metadata
// lives there), and a redirect is not followed: it would hand the signed body
// to another address.
var client = newClient()

func newClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: 10 * time.Second, Control: refuseMetadata}).DialContext
	return &http.Client{
		Timeout:       15 * time.Second,
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func refuseMetadata(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip != nil && (ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() || ip.Equal(net.ParseIP("fd00:ec2::254"))) {
		return safehttp.ErrBlocked
	}
	return nil
}

// Text is the plain message for chat apps: title, body and link. A link
// that is not a full address would not open in a chat, so it is left out.
func Text(m Message) string {
	var b strings.Builder
	if m.Title != "" {
		b.WriteString(m.Title)
		b.WriteString("\n")
	}
	b.WriteString(m.Body)
	if strings.HasPrefix(m.URL, "https://") || strings.HasPrefix(m.URL, "http://") {
		b.WriteString("\n")
		b.WriteString(m.URL)
	}
	return strings.TrimSpace(b.String())
}

// PostJSON sends body as JSON and fails on any answer that is not 2xx. The
// error names only the host, never the full address, because some services
// (Telegram) put the secret token in the path. Packages for other chat
// services use it.
func PostJSON(ctx context.Context, url string, body any, header http.Header) error {
	return postJSON(ctx, client, url, body, header)
}

func postJSON(ctx context.Context, client *http.Client, url string, body any, header http.Header) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header[k] = v
	}
	res, err := client.Do(req) // #nosec G704 -- the address comes from the app's own settings, not from users
	if err != nil {
		var ue *neturl.Error
		if errors.As(err, &ue) { // its text holds the full address, and Telegram's has the bot token
			err = ue.Err
		}
		return fmt.Errorf("notify: %s: %w", req.URL.Host, err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		short, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("notify: %s answered %d: %s", req.URL.Host, res.StatusCode, strings.TrimSpace(string(short)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	return nil
}

// Webhook POSTs the message as JSON to url, for your own WhatsApp gateway,
// Slack, n8n or anything else. With a secret, each request carries
// X-Arves-Timestamp and X-Arves-Signature (sha256=HMAC of "timestamp.body"),
// which the receiver checks with VerifyWebhook.
//
// url comes from your own settings. For an address that a customer or user
// typed, use CustomerWebhook.
func Webhook(url, secret string) Channel { return webhook(client, url, secret) }

// CustomerWebhook is Webhook for an address that a customer or user gave you:
// it refuses private, loopback and metadata addresses, also after DNS (see
// package safehttp).
func CustomerWebhook(url, secret string) Channel {
	return webhook(customerClient, url, secret)
}

var customerClient = noRedirect(safehttp.New(safehttp.Options{Timeout: 15 * time.Second, MaxResponse: 1 << 20}))

func noRedirect(c *http.Client) *http.Client {
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c
}

func webhook(client *http.Client, url, secret string) Channel {
	return func(ctx context.Context, m Message) error {
		payload := map[string]any{
			"user_id": m.UserID, "email": m.Email, "phone": m.Phone, "telegram_chat": m.TelegramChat,
			"title": m.Title, "body": m.Body, "url": m.URL, "text": Text(m),
			"sent_at": time.Now().UTC().Format(time.RFC3339),
		}
		b, _ := json.Marshal(payload)
		h := http.Header{}
		if secret != "" {
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			h.Set("X-Arves-Timestamp", ts)
			h.Set("X-Arves-Signature", sign(secret, ts, b))
		}
		return postJSON(ctx, client, url, json.RawMessage(b), h)
	}
}

func sign(secret, ts string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// ErrBadSignature means a webhook was not signed with the shared secret, or is too old.
var ErrBadSignature = errors.New("notify: webhook signature is wrong or too old")

// VerifyWebhook checks a request sent by Webhook and returns its body.
// Requests older than maxAge (default 5 minutes) are refused, so a copied
// request cannot be replayed later.
func VerifyWebhook(r *http.Request, secret string, maxAge time.Duration) ([]byte, error) {
	if maxAge <= 0 {
		maxAge = 5 * time.Minute
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	ts := r.Header.Get("X-Arves-Timestamp")
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || secret == "" {
		return nil, ErrBadSignature
	}
	if age := time.Since(time.Unix(n, 0)); age > maxAge || age < -time.Minute {
		return nil, ErrBadSignature
	}
	if !hmac.Equal([]byte(sign(secret, ts, body)), []byte(r.Header.Get("X-Arves-Signature"))) {
		return nil, ErrBadSignature
	}
	return body, nil
}

var (
	extMu    sync.RWMutex
	channels = map[string]Channel{}
)

// Extend adds a named channel. Packages call it when the app starts, so
// app code can use a channel without importing the package:
//
//	// arves install telegram does this for you:
//	notify.Extend("telegram", telegram.New(token))
//	// anywhere in the app:
//	notify.Send(ctx, msg, notify.Mail(app.Mailer), notify.Via("telegram"))
func Extend(name string, ch Channel) {
	extMu.Lock()
	defer extMu.Unlock()
	channels[name] = ch
}

// Via returns the channel added under name. If no package added it, sending
// through it fails with ARV-NTF-001 and says which package to install.
func Via(name string) Channel {
	return func(ctx context.Context, m Message) error {
		extMu.RLock()
		ch := channels[name]
		extMu.RUnlock()
		if ch == nil {
			return errs.New("ARV-NTF-001", name)
		}
		return ch(ctx, m)
	}
}
