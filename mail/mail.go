// Package mail sends email through SMTP, or writes it to the log while coding.
//
//	err := app.Mailer.Send(ctx, mail.Message{
//	    To: []string{"budi@contoh.com"}, Subject: "Pesanan diterima",
//	    HTML: html, Text: "Terima kasih, pesanan kamu kami terima.",
//	})
//
// Settings: MAIL_DRIVER (smtp|log), MAIL_HOST, MAIL_PORT, MAIL_USERNAME,
// MAIL_PASSWORD, MAIL_FROM.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"net/textproto"
	"os"
	"strings"
	"time"
)

// Message is one email.
type Message struct {
	From    string
	To      []string
	Cc      []string
	Bcc     []string
	ReplyTo string
	Subject string
	Text    string
	HTML    string
}

// Mailer sends messages.
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// FromEnv picks the mailer from MAIL_DRIVER. Default: log.
func FromEnv(log *slog.Logger) Mailer {
	from := os.Getenv("MAIL_FROM")
	if os.Getenv("MAIL_DRIVER") == "smtp" {
		port := os.Getenv("MAIL_PORT")
		if port == "" {
			port = "587"
		}
		return &SMTP{Host: os.Getenv("MAIL_HOST"), Port: port, User: os.Getenv("MAIL_USERNAME"), Pass: os.Getenv("MAIL_PASSWORD"), From: from}
	}
	return &Log{Logger: log, From: from, ShowText: os.Getenv("APP_ENV") != "production"}
}

// Log writes messages to the log instead of sending them.
type Log struct {
	Logger *slog.Logger
	From   string
	Sent   []Message // kept for tests
	// ShowText also logs the text body, so links such as "verify your email"
	// can be opened while coding. FromEnv turns it off in production.
	ShowText bool
}

func (l *Log) Send(_ context.Context, m Message) error {
	if m.From == "" {
		m.From = l.From
	}
	l.Sent = append(l.Sent, m)
	if l.Logger != nil {
		attrs := []any{"to", strings.Join(m.To, ","), "subject", m.Subject}
		if l.ShowText {
			attrs = append(attrs, "text", m.Text)
		}
		l.Logger.Info("mail (not sent, MAIL_DRIVER=log)", attrs...)
	}
	return nil
}

// SMTP sends through an SMTP server with STARTTLS (port 587) or TLS (465).
type SMTP struct {
	Host, Port, User, Pass, From string
}

// SendTimeout is the longest one SMTP send may take, from connecting to the
// last reply. A shorter deadline on ctx wins.
var SendTimeout = 2 * time.Minute

func (s *SMTP) Send(ctx context.Context, m Message) error {
	if m.From == "" {
		m.From = s.From
	}
	body, err := Build(m)
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(s.Host, s.Port)
	d := net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	if s.Port == "465" {
		td := tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: s.Host}}
		conn, err = td.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	// A mail server that stops answering must not hold this goroutine (and
	// the request or job behind it) forever.
	deadline := time.Now().Add(SendTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	if err := conn.SetDeadline(deadline); err != nil {
		conn.Close()
		return err
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return err
	}
	defer c.Close()
	if s.Port != "465" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: s.Host}); err != nil {
				return err
			}
		}
	}
	if s.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.User, s.Pass, s.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(address(m.From)); err != nil {
		return err
	}
	for _, rcpt := range append(append(append([]string{}, m.To...), m.Cc...), m.Bcc...) {
		if err := c.Rcpt(address(rcpt)); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(body); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func address(s string) string {
	if i := strings.LastIndex(s, "<"); i >= 0 {
		return strings.Trim(s[i:], "<> ")
	}
	return strings.TrimSpace(s)
}

// Build writes the raw MIME message with text and HTML parts. It refuses
// line breaks in any address or the subject, which would let someone add
// their own headers or recipients.
func Build(m Message) ([]byte, error) {
	for _, v := range append(append(append([]string{m.From, m.Subject, m.ReplyTo}, m.To...), m.Cc...), m.Bcc...) {
		if strings.ContainsAny(v, "\r\n") {
			return nil, fmt.Errorf("mail: header value has a line break") // header injection
		}
	}
	var b bytes.Buffer
	h := func(k, v string) {
		if v != "" {
			b.WriteString(k + ": " + v + "\r\n")
		}
	}
	h("From", m.From)
	h("To", strings.Join(m.To, ", "))
	h("Cc", strings.Join(m.Cc, ", "))
	h("Reply-To", m.ReplyTo)
	h("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	h("Date", time.Now().Format(time.RFC1123Z))
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	h("Message-ID", "<"+hex.EncodeToString(id)+"@arves>")
	h("MIME-Version", "1.0")
	mw := multipart.NewWriter(&b)
	h("Content-Type", "multipart/alternative; boundary="+mw.Boundary())
	b.WriteString("\r\n")
	part := func(ct, body string) error {
		w, err := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {ct + "; charset=utf-8"}, "Content-Transfer-Encoding": {"quoted-printable"}})
		if err != nil {
			return err
		}
		q := quotedprintable.NewWriter(w)
		q.Write([]byte(body))
		return q.Close()
	}
	if m.Text != "" {
		if err := part("text/plain", m.Text); err != nil {
			return nil, err
		}
	}
	if m.HTML != "" {
		if err := part("text/html", m.HTML); err != nil {
			return nil, err
		}
	}
	mw.Close()
	return b.Bytes(), nil
}
