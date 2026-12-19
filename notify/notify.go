// Package notify sends one notification through several channels: email,
// the in-app list (database) and a signed webhook. Packages add more
// (arves install telegram, arves install whatsapp) through Extend and Via.
//
//	notify.Send(ctx, notify.Message{
//	    UserID: u.ID, Email: u.Email,
//	    Title: "Pesanan dikirim", Body: "Pesanan #12 sedang diantar.", URL: "/orders/12",
//	}, notify.Mail(app.Mailer), notify.Database(app.DB))
package notify

import (
	"context"
	"errors"
	"html"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/mail"
)

// Message is what the user should know.
type Message struct {
	UserID int64
	Email  string
	Phone  string // for WhatsApp: country code and number, digits only, like 6281234567890
	// TelegramChat is the chat id the user got from your bot, for Telegram.
	TelegramChat string
	Title        string
	Body         string
	URL          string // use a full https:// address for chat channels
}

// Channel delivers a message one way.
type Channel func(ctx context.Context, m Message) error

// Send delivers m on every channel and returns the errors joined.
func Send(ctx context.Context, m Message, channels ...Channel) error {
	var errs []error
	for _, ch := range channels {
		if err := ch(ctx, m); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Mail sends the message as an email.
func Mail(m mail.Mailer) Channel {
	return func(ctx context.Context, n Message) error {
		if n.Email == "" {
			return nil
		}
		body := "<p>" + html.EscapeString(n.Body) + "</p>"
		if n.URL != "" {
			body += `<p><a href="` + html.EscapeString(n.URL) + `">Lihat</a></p>`
		}
		return m.Send(ctx, mail.Message{To: []string{n.Email}, Subject: n.Title, Text: n.Body, HTML: body})
	}
}

// Notification is a row of the notifications table.
type Notification struct {
	ID        int64      `db:"id"`
	UserID    int64      `db:"user_id"`
	Title     string     `db:"title"`
	Body      string     `db:"body"`
	URL       string     `db:"url"`
	ReadAt    *time.Time `db:"read_at"`
	CreatedAt time.Time  `db:"created_at"`
}

// TableName is "notifications".
func (Notification) TableName() string { return "notifications" }

// Database stores the message for the in-app list.
func Database(db *database.DB) Channel {
	return func(ctx context.Context, n Message) error {
		row := Notification{UserID: n.UserID, Title: n.Title, Body: n.Body, URL: n.URL, CreatedAt: time.Now().UTC()}
		return database.For[Notification](db).Create(ctx, &row)
	}
}

// Unread lists a user's unread notifications, newest first.
func Unread(ctx context.Context, db *database.DB, userID int64) ([]Notification, error) {
	return database.For[Notification](db).Where("user_id", userID).WhereNull("read_at").OrderBy("-id").Limit(50).Get(ctx)
}

// MarkRead marks notifications as read.
func MarkRead(ctx context.Context, db *database.DB, userID int64, ids ...any) error {
	_, err := database.For[Notification](db).Where("user_id", userID).WhereIn("id", ids...).
		Update(ctx, map[string]any{"read_at": time.Now().UTC()})
	return err
}

// RegisterMigrations adds the notifications table.
// It is safe to call more than once.
func RegisterMigrations() { registerOnce.Do(registerMigrations) }

var registerOnce sync.Once

func registerMigrations() {
	migrate.Register("0000_00_00_000020_create_notifications_table",
		func(s *migrate.Schema) error {
			return s.Create("notifications", func(t *migrate.Table) {
				t.ID()
				t.ForeignID("user_id").Index()
				t.String("title")
				t.Text("body")
				t.String("url").Default("")
				t.DateTime("read_at").Nullable()
				t.DateTime("created_at")
			})
		},
		func(s *migrate.Schema) error { return s.Drop("notifications") })
}
