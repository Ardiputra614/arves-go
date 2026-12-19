// Package telegram sends ARVES GO notifications from a Telegram bot.
//
// Install it with arves install telegram, set TELEGRAM_BOT_TOKEN in .env,
// and send:
//
//	notify.Send(ctx, notify.Message{TelegramChat: chatID, Title: "Pesanan dikirim", Body: "..."},
//	    notify.Via("telegram"))
package telegram

import (
	"context"
	"errors"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/notify"
)

// API is Telegram's Bot API address. Tests and self-hosted Bot API servers change it.
var API = "https://api.telegram.org"

// Register adds the "telegram" channel, read from TELEGRAM_BOT_TOKEN.
// arves install telegram calls it from app/providers/providers.go.
func Register(_ *foundation.App) {
	notify.Extend("telegram", New(config.Env("TELEGRAM_BOT_TOKEN", "")))
}

// New sends from the bot with this token to Message.TelegramChat. Make a
// bot with @BotFather; each user presses Start in your bot first, and you
// save the chat id it reports. Messages without a chat id are skipped.
func New(botToken string) notify.Channel {
	return func(ctx context.Context, m notify.Message) error {
		if m.TelegramChat == "" {
			return nil
		}
		if botToken == "" {
			return errors.New("telegram: TELEGRAM_BOT_TOKEN is empty")
		}
		return notify.PostJSON(ctx, API+"/bot"+botToken+"/sendMessage", map[string]any{
			"chat_id": m.TelegramChat, "text": notify.Text(m), "disable_web_page_preview": true,
		}, nil)
	}
}
