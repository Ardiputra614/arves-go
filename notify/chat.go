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
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"time"
)

// These are the services' addresses. Tests and self-hosted proxies change them.
var (
	TelegramAPI = "https://api.telegram.org"
	// WhatsAppAPI is Meta's Graph API with its version. Meta retires a
	// version about two years after release; raise it when that happens.
	WhatsAppAPI = "https://graph.facebook.com/v26.0"
)

var client = &http.Client{Timeout: 15 * time.Second}

// text is the plain message for chat apps. A link that is not a full
// address would not open in a chat, so it is left out.
func text(m Message) string {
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

func post(ctx context.Context, url string, body any, header http.Header) error {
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

// Telegram sends the message from your bot to Message.TelegramChat. Make a
// bot with @BotFather; the user must press Start in your bot first, and you
// save the chat id it reports.
//
//	notify.Telegram(config.Env("TELEGRAM_BOT_TOKEN", ""))
func Telegram(botToken string) Channel {
	return func(ctx context.Context, m Message) error {
		if m.TelegramChat == "" {
			return nil
		}
		if botToken == "" {
			return errors.New("notify: TELEGRAM_BOT_TOKEN is empty")
		}
		return post(ctx, TelegramAPI+"/bot"+botToken+"/sendMessage", map[string]any{
			"chat_id": m.TelegramChat, "text": text(m), "disable_web_page_preview": true,
		}, nil)
	}
}

// WhatsApp sends a text through Meta's WhatsApp Cloud API to Message.Phone.
// Meta only delivers free text within 24 hours after the user last wrote to
// you; outside that window use WhatsAppTemplate.
//
//	notify.WhatsApp(config.Env("WHATSAPP_TOKEN", ""), config.Env("WHATSAPP_PHONE_ID", ""))
func WhatsApp(token, phoneNumberID string) Channel {
	return whatsApp(token, phoneNumberID, func(m Message) map[string]any {
		return map[string]any{"type": "text", "text": map[string]any{"body": text(m), "preview_url": false}}
	})
}

// WhatsAppTemplate sends a template you made and Meta approved, with two
// body variables: {{1}} is the title and {{2}} the body.
func WhatsAppTemplate(token, phoneNumberID, template, lang string) Channel {
	return whatsApp(token, phoneNumberID, func(m Message) map[string]any {
		return map[string]any{"type": "template", "template": map[string]any{
			"name": template, "language": map[string]string{"code": lang},
			"components": []any{map[string]any{"type": "body", "parameters": []any{
				map[string]string{"type": "text", "text": m.Title},
				map[string]string{"type": "text", "text": m.Body},
			}}},
		}}
	})
}

func whatsApp(token, phoneNumberID string, content func(Message) map[string]any) Channel {
	return func(ctx context.Context, m Message) error {
		phone := strings.TrimPrefix(strings.ReplaceAll(m.Phone, " ", ""), "+")
		if phone == "" {
			return nil
		}
		if token == "" || phoneNumberID == "" {
			return errors.New("notify: WHATSAPP_TOKEN or WHATSAPP_PHONE_ID is empty")
		}
		body := content(m)
		body["messaging_product"] = "whatsapp"
		body["to"] = phone
		return post(ctx, WhatsAppAPI+"/"+phoneNumberID+"/messages", body,
			http.Header{"Authorization": {"Bearer " + token}})
	}
}

// Webhook POSTs the message as JSON to url, for your own WhatsApp gateway,
// Slack, n8n or anything else. With a secret, each request carries
// X-Arves-Timestamp and X-Arves-Signature (sha256=HMAC of "timestamp.body"),
// which the receiver checks with VerifyWebhook.
func Webhook(url, secret string) Channel {
	return func(ctx context.Context, m Message) error {
		payload := map[string]any{
			"user_id": m.UserID, "email": m.Email, "phone": m.Phone, "telegram_chat": m.TelegramChat,
			"title": m.Title, "body": m.Body, "url": m.URL, "text": text(m),
			"sent_at": time.Now().UTC().Format(time.RFC3339),
		}
		b, _ := json.Marshal(payload)
		h := http.Header{}
		if secret != "" {
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			h.Set("X-Arves-Timestamp", ts)
			h.Set("X-Arves-Signature", sign(secret, ts, b))
		}
		return post(ctx, url, json.RawMessage(b), h)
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
