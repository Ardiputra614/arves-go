package payment

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/Ardiputra614/arves-go/web"
)

// Webhook answers the notices of a gateway. It refuses a wrong signature,
// asks the gateway for the real status, makes sure that status is about the
// same order, and calls update with it.
//
// Gateways repeat a notice until it is answered, and may send two at once, so
// update must be safe to run twice. In update, look the order up by
// s.OrderID, compare s.Covers(price), and change it only when it still waits:
//
//	n, err := orders.Where("number", s.OrderID).Where("status", "waiting").
//	    Update(ctx, map[string]any{"status": "paid"})
//
// An error from update answers 500, so the gateway tries again later.
func Webhook(g Gateway, update func(ctx context.Context, s Status) error) web.Handler {
	return func(c *web.Context) error {
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, 64<<10))
		if err != nil {
			return answer(c, http.StatusBadRequest, "unreadable")
		}
		ref, err := g.Notice(c.Request, body)
		switch {
		case errors.Is(err, ErrSignature):
			c.Logger().Warn("payment webhook: wrong signature", "gateway", g.Name())
			return answer(c, http.StatusUnauthorized, "invalid signature")
		case err != nil:
			return answer(c, http.StatusBadRequest, "invalid notice")
		}
		ctx := c.Context()
		s, err := g.Status(ctx, ref)
		if errors.Is(err, ErrNotFound) {
			// A test notice from the gateway's dashboard, or a made-up one.
			return answer(c, http.StatusOK, "ignored")
		}
		if err != nil {
			c.Logger().Warn("payment webhook: status could not be checked", "gateway", g.Name(), "order", ref.OrderID, "error", err)
			return answer(c, http.StatusServiceUnavailable, "try again")
		}
		// A real payment of a cheap order must not settle a dear one.
		if s.OrderID == "" || s.OrderID != ref.OrderID {
			c.Logger().Warn("payment webhook: the payment belongs to another order", "gateway", g.Name(), "order", ref.OrderID, "belongs_to", s.OrderID)
			return answer(c, http.StatusBadRequest, "order mismatch")
		}
		if err := update(ctx, s); err != nil {
			return err
		}
		return answer(c, http.StatusOK, string(s.State))
	}
}

func answer(c *web.Context, status int, msg string) error {
	return c.JSON(status, web.Map{"success": status == http.StatusOK, "message": msg})
}
