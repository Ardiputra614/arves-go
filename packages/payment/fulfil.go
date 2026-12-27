package payment

import (
	"context"
	"log/slog"

	"github.com/Ardiputra614/arves-go/database"
)

// Fulfil makes the update function of Webhook that is safe by construction.
// It acts only on a Paid status that covers the price of the order, and runs
// claim and deliver in one transaction, so a notice sent twice (or twice at
// once) delivers once and a failed delivery is tried again.
//
//	payment.Webhook(payment.Default(), payment.Fulfil(app.DB,
//	    func(ctx context.Context, tx *database.DB, order string) (int64, error) {
//	        o, err := database.For[Order](tx).Where("number", order).First(ctx)
//	        return o.Total, err
//	    },
//	    func(ctx context.Context, tx *database.DB, order string) (int64, error) {
//	        // the condition on status is what makes it happen once
//	        return database.For[Order](tx).Where("number", order).Where("status", "waiting").
//	            Update(ctx, map[string]any{"status": "paid"})
//	    },
//	    func(ctx context.Context, tx *database.DB, s payment.Status) error {
//	        return queueDelivery(ctx, tx, s.OrderID) // call other services from a job
//	    }))
//
// Pending, expired, failed and refunded statuses change nothing. Handle a
// refund with your own function around the one returned here.
func Fulfil(db *database.DB,
	price func(ctx context.Context, tx *database.DB, orderID string) (int64, error),
	claim func(ctx context.Context, tx *database.DB, orderID string) (int64, error),
	deliver func(ctx context.Context, tx *database.DB, s Status) error,
) func(context.Context, Status) error {
	return func(ctx context.Context, s Status) error {
		if s.State != Paid {
			return nil
		}
		return db.Transaction(ctx, func(tx *database.DB) error {
			want, err := price(ctx, tx, s.OrderID)
			if database.IsNotFound(err) {
				slog.WarnContext(ctx, "payment: paid order is not known", "order", s.OrderID)
				return nil
			}
			if err != nil {
				return err
			}
			if !s.Covers(want) {
				slog.ErrorContext(ctx, "payment: the amount paid does not match the order; check it by hand", "order", s.OrderID, "paid", s.Amount, "price", want)
				return nil
			}
			n, err := claim(ctx, tx, s.OrderID)
			if err != nil || n == 0 {
				return err // 0: already done
			}
			return deliver(ctx, tx, s)
		})
	}
}
