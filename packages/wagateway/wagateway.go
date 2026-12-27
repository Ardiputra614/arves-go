// Package wagateway sends WhatsApp messages through your own wa-gateway
// (github.com/Ardiputra614/wa-gateway) and manages the linked number.
//
// Install it with arves install wagateway, set WA_GATEWAY_URL and
// WA_GATEWAY_KEY in .env, and send:
//
//	notify.Send(ctx, notify.Message{Phone: "0812...", Title: "Pesanan dikirim", Body: "..."},
//	    notify.Via("wagateway"))
//
// For Meta's official WhatsApp API use the whatsapp package instead.
package wagateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/notify"
)

// Client talks to one wa-gateway.
type Client struct {
	URL  string
	Key  string
	HTTP *http.Client // default: 15 seconds
}

var (
	// ErrNotConfigured means that WA_GATEWAY_URL or WA_GATEWAY_KEY is empty.
	ErrNotConfigured = errors.New("wagateway: WA_GATEWAY_URL or WA_GATEWAY_KEY is empty")
	// ErrNoQR means that there is no QR code yet, or the number is linked.
	ErrNoQR = errors.New("wagateway: no QR code now, or the number is already linked")
	// ErrPhone means that a phone number has no digits.
	ErrPhone = errors.New("wagateway: the phone number is not valid")
)

// FromEnv reads WA_GATEWAY_URL and WA_GATEWAY_KEY.
func FromEnv() *Client {
	return &Client{URL: strings.TrimRight(config.Env("WA_GATEWAY_URL", ""), "/"), Key: config.Env("WA_GATEWAY_KEY", "")}
}

// Register adds the "wagateway" channel. arves install wagateway calls it
// from app/providers/providers.go.
func Register(_ *foundation.App) { notify.Extend("wagateway", FromEnv().Channel()) }

// Channel sends notifications to Message.Phone. Messages without a phone
// number are skipped.
func (c *Client) Channel() notify.Channel {
	return func(ctx context.Context, m notify.Message) error {
		if m.Phone == "" {
			return nil
		}
		_, err := c.Send(ctx, m.Phone, notify.Text(m), "")
		return err
	}
}

// Configured reports whether the address and key are filled in.
func (c *Client) Configured() bool { return c != nil && c.URL != "" && c.Key != "" }

// Phone writes a number as the gateway wants it, digits with the country
// code; "" when it has no digits. A number that starts with + or 00 already
// has its country code; any other number is Indonesian (0812... is 62812...).
func Phone(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	p := b.String()
	switch {
	case strings.HasPrefix(strings.TrimSpace(s), "+"):
		return p
	case strings.HasPrefix(p, "00"):
		return p[2:]
	case p == "" || strings.HasPrefix(p, "62"):
		return p
	case strings.HasPrefix(p, "0"):
		return "62" + p[1:]
	}
	return "62" + p
}

// Message is one message in the queue of the gateway.
type Message struct {
	ID        string `json:"id"`
	Ref       string `json:"ref"`
	To        string `json:"to"`
	Type      string `json:"type"`
	Status    string `json:"status"` // queued, sent, failed, ...
	Attempts  int    `json:"attempts"`
	Error     string `json:"error"`
	CreatedAt string `json:"createdAt"`
	SentAt    string `json:"sentAt"`
	Content   struct {
		Text string `json:"text"`
	} `json:"content"`
}

// Send puts a text message in the queue of the gateway. The gateway sends a
// message with the same ref only once, so a job may safely run again:
//
//	wa.Send(ctx, order.Phone, "Pesananmu dikirim", "toko:"+order.Number+":sent")
//
// Leave ref empty to always send.
func (c *Client) Send(ctx context.Context, to, text, ref string) (Message, error) {
	phone := Phone(to)
	if phone == "" {
		return Message{}, ErrPhone
	}
	body := map[string]string{"to": phone, "text": text}
	if ref != "" {
		body["ref"] = ref[:min(len(ref), 128)]
	}
	var out struct {
		Message Message `json:"message"`
	}
	err := c.json(ctx, http.MethodPost, "/api/messages", body, &out)
	return out.Message, err
}

// Messages lists the newest messages; status "" means all.
func (c *Client) Messages(ctx context.Context, status string, limit int) ([]Message, error) {
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if status != "" {
		q.Set("status", status)
	}
	var out struct {
		Messages []Message `json:"messages"`
	}
	err := c.json(ctx, http.MethodGet, "/api/messages?"+q.Encode(), nil, &out)
	return out.Messages, err
}

// Status is the connection and the queue of the gateway.
type Status struct {
	WhatsApp struct {
		State string `json:"state"` // open when the number is linked and online
		Me    *struct {
			ID    string `json:"id"`
			Phone string `json:"phone"`
			Name  string `json:"name"`
		} `json:"me"`
		HasQR       bool   `json:"hasQr"`
		PairingCode string `json:"pairingCode"`
	} `json:"whatsapp"`
	Queue struct {
		PausedReason  string         `json:"pausedReason"`
		RatePerMinute int            `json:"ratePerMinute"`
		RatePerDay    int            `json:"ratePerDay"`
		SentLast24h   int            `json:"sentLast24h"`
		Counts        map[string]int `json:"counts"`
	} `json:"queue"`
}

// Status reads the connection and the queue.
func (c *Client) Status(ctx context.Context) (Status, error) {
	var s Status
	err := c.json(ctx, http.MethodGet, "/api/status", nil, &s)
	return s, err
}

// QR is the code that links a number, as a PNG. Show it to admins only: who
// scans it, sends as you.
func (c *Client) QR(ctx context.Context) ([]byte, error) {
	status, raw, err := c.call(ctx, http.MethodGet, "/api/qr", nil)
	switch {
	case err != nil:
		return nil, err
	case status == http.StatusNotFound:
		return nil, ErrNoQR
	case status >= 300:
		return nil, refused(status, raw)
	}
	return raw, nil
}

// PairingCode asks for a code to link phone without a QR code.
func (c *Client) PairingCode(ctx context.Context, phone string) (string, error) {
	phone = Phone(phone)
	if phone == "" {
		return "", ErrPhone
	}
	var out struct {
		Code string `json:"code"`
	}
	err := c.json(ctx, http.MethodPost, "/api/pairing-code", map[string]string{"phone": phone}, &out)
	return out.Code, err
}

// Logout unlinks the number; the gateway then makes a new QR code.
func (c *Client) Logout(ctx context.Context) error {
	return c.json(ctx, http.MethodPost, "/api/logout", map[string]string{}, &map[string]any{})
}

// defaultHTTP does not follow a redirect to another host, which would take
// the keys of the request with it.
var defaultHTTP = &http.Client{Timeout: 15 * time.Second, CheckRedirect: sameHost}

func sameHost(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
		return http.ErrUseLastResponse
	}
	return nil
}

func (c *Client) call(ctx context.Context, method, path string, body any) (int, []byte, error) {
	if !c.Configured() {
		return 0, nil, ErrNotConfigured
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, r)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Key)
	client := c.HTTP
	if client == nil {
		client = defaultHTTP
	}
	res, err := client.Do(req) // #nosec G704 -- the address comes from the app's own settings, not from users
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	return res.StatusCode, raw, err
}

func (c *Client) json(ctx context.Context, method, path string, body, out any) error {
	status, raw, err := c.call(ctx, method, path, body)
	if err != nil {
		return err
	}
	if status >= 300 {
		return refused(status, raw)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil // accepted without details
	}
	return json.Unmarshal(raw, out)
}

// refused reads {"error": "..."} from the gateway.
func refused(status int, raw []byte) error {
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &e)
	if e.Error == "" {
		e.Error = strings.TrimSpace(string(raw))
	}
	if r := []rune(e.Error); len(r) > 200 {
		e.Error = string(r[:200])
	}
	return fmt.Errorf("wa-gateway answered %d: %s", status, e.Error)
}
