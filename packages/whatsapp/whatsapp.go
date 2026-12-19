// Package whatsapp sends ARVES GO notifications through Meta's WhatsApp
// Cloud API.
//
// Install it with arves install whatsapp, set WHATSAPP_TOKEN and
// WHATSAPP_PHONE_ID in .env, and send:
//
//	notify.Send(ctx, notify.Message{Phone: "6281234567890", Title: "Pesanan dikirim", Body: "..."},
//	    notify.Via("whatsapp"))
//
// Using your own WhatsApp gateway instead? notify.Webhook in the core sends
// a signed request to it; this package is not needed for that.
package whatsapp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/notify"
)

// API is Meta's Graph API with its version. Meta retires a version about
// two years after release; raise it when that happens.
var API = "https://graph.facebook.com/v26.0"

// Register adds the "whatsapp" channel from WHATSAPP_TOKEN and
// WHATSAPP_PHONE_ID. With WHATSAPP_TEMPLATE set it sends that template
// (language WHATSAPP_TEMPLATE_LANG, default id) instead of free text.
// arves install whatsapp calls it from app/providers/providers.go.
func Register(_ *foundation.App) {
	token, phoneID := config.Env("WHATSAPP_TOKEN", ""), config.Env("WHATSAPP_PHONE_ID", "")
	ch := New(token, phoneID)
	if tpl := config.Env("WHATSAPP_TEMPLATE", ""); tpl != "" {
		ch = Template(token, phoneID, tpl, config.Env("WHATSAPP_TEMPLATE_LANG", "id"))
	}
	notify.Extend("whatsapp", ch)
}

// New sends free text to Message.Phone. Meta only delivers free text within
// 24 hours after the user last wrote to you; outside that window use Template.
func New(token, phoneNumberID string) notify.Channel {
	return send(token, phoneNumberID, func(m notify.Message) map[string]any {
		return map[string]any{"type": "text", "text": map[string]any{"body": notify.Text(m), "preview_url": false}}
	})
}

// Template sends a template you made and Meta approved, with two body
// variables: {{1}} is the title and {{2}} the body.
func Template(token, phoneNumberID, template, lang string) notify.Channel {
	return send(token, phoneNumberID, func(m notify.Message) map[string]any {
		return map[string]any{"type": "template", "template": map[string]any{
			"name": template, "language": map[string]string{"code": lang},
			"components": []any{map[string]any{"type": "body", "parameters": []any{
				map[string]string{"type": "text", "text": m.Title},
				map[string]string{"type": "text", "text": m.Body},
			}}},
		}}
	})
}

func send(token, phoneNumberID string, content func(notify.Message) map[string]any) notify.Channel {
	return func(ctx context.Context, m notify.Message) error {
		phone := strings.TrimPrefix(strings.ReplaceAll(m.Phone, " ", ""), "+")
		if phone == "" {
			return nil
		}
		if token == "" || phoneNumberID == "" {
			return errors.New("whatsapp: WHATSAPP_TOKEN or WHATSAPP_PHONE_ID is empty")
		}
		body := content(m)
		body["messaging_product"] = "whatsapp"
		body["to"] = phone
		return notify.PostJSON(ctx, API+"/"+phoneNumberID+"/messages", body,
			http.Header{"Authorization": {"Bearer " + token}})
	}
}
