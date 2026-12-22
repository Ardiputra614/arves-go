package foundation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Ardiputra614/arves-go/mail"
	"github.com/Ardiputra614/arves-go/queue"
)

// mailJob is the queue name for MailLater.
const mailJob = "arves:mail"

// MailLater sends an email through the queue, so the visitor does not wait
// for the mail server and the response time does not tell whether an email
// was sent (which would show who has an account). A failed send is retried
// like any job.
//
// The message is encrypted with APP_KEY in the queue, because it may hold a
// password reset link. With QUEUE_DRIVER=database a worker must run
// (`arves queue:work`). With APP_ENV=testing it is sent at once, so tests can
// read it.
func (a *App) MailLater(ctx context.Context, m mail.Message) error {
	if a.Config.Env == "testing" {
		return a.Mailer.Send(ctx, m)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	sealed, err := a.Keys.Encrypt(b)
	if err != nil {
		return err
	}
	return a.Queue.Push(ctx, a.mailJobName(), sealed, 0)
}

// mailJobName is the same in every process for the database queue. The
// memory queue lives in this app only, so its name is unique per app: two
// apps in one process (tests) never send each other's mail.
func (a *App) mailJobName() string {
	if _, ok := a.Queue.(*queue.Memory); ok {
		return fmt.Sprintf("%s:%p", mailJob, a)
	}
	return mailJob
}

func (a *App) registerMailJob() {
	h := func(ctx context.Context, payload []byte) error {
		var sealed string
		if err := json.Unmarshal(payload, &sealed); err != nil {
			return err
		}
		b, err := a.Keys.Decrypt(sealed)
		if err != nil {
			return errors.New("mail job: cannot decrypt, is APP_KEY the same on every server?")
		}
		var m mail.Message
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
		return a.Mailer.Send(ctx, m)
	}
	queue.Register(mailJob, h)
	queue.Register(a.mailJobName(), h)
}
