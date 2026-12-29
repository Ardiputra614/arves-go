// Package payment takes payments through Indonesian gateways: Tripay,
// Midtrans, iPaymu and AidiPay, all behind the same Gateway.
//
// Install it with arves install payment, choose PAYMENT_GATEWAY in .env, and:
//
//	pay, err := payment.Default().Create(ctx, payment.Order{
//	    ID: "INV-1", Amount: 50000, Item: "Kaos", Method: "qris",
//	    Name: "Rina", Email: "rina@contoh.id", NotifyURL: "https://toko.id/webhook/payment",
//	})
//	// show pay.Code (virtual account), pay.QR, or send the buyer to pay.URL
//
//	app.Stateless(foundation.StatelessOptions{InMaintenance: true}, func(r *router.Router) {
//	    r.Post("/webhook/payment", payment.Webhook(payment.Default(), orders.Paid))
//	})
//
// A notice from a gateway is never believed: Webhook checks its signature
// and then asks the gateway itself whether the order was paid.
package payment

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
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
)

// Gateway is one payment service.
type Gateway interface {
	// Name is tripay, midtrans, ipaymu or aidipay.
	Name() string
	// Configured reports whether the keys are filled in.
	Configured() bool
	// Create asks the gateway for a way to pay the order.
	Create(ctx context.Context, o Order) (Payment, error)
	// Status asks the gateway how the payment stands. Midtrans looks it up by
	// Ref.OrderID, Tripay, iPaymu and AidiPay by Ref.ID (Payment.ID).
	Status(ctx context.Context, ref Ref) (Status, error)
	// Notice checks the signature of a webhook request and reads which
	// payment it is about. What it claims about the payment is not returned,
	// because only Status can be trusted.
	Notice(r *http.Request, body []byte) (Ref, error)
}

// Order is what the buyer pays for. Amount is in whole rupiah.
type Order struct {
	ID     string // your own unique number; it comes back in the webhook
	Amount int64
	Item   string // shown to the buyer; default the ID
	// Method is bca, bni, bri, mandiri, permata, cimb, bsi, danamon, qris,
	// alfamart, indomaret, gopay, shopeepay, ovo, dana or credit_card, or a
	// code of the gateway itself. "" lets the buyer choose on the gateway's
	// page (not with Tripay).
	Method string
	// Kind is worked out from Method. Set it only for a code that this
	// package does not know.
	Kind  Kind
	Name  string
	Email string
	Phone string
	// NotifyURL is the full address of the Webhook route.
	NotifyURL string
	// ReturnURL is where the gateway's page sends the buyer afterwards.
	ReturnURL string
	// Expires is how long the buyer has, 24 hours when zero. It is kept
	// within what the gateway accepts for the method.
	Expires time.Duration
	// OnlyMethod refuses to fall back to a page with every method when
	// Method is not active at Midtrans.
	OnlyMethod bool
}

// Kind is how a method is paid.
type Kind string

// Kinds of payment.
const (
	VA    Kind = "va"    // a virtual account number: Payment.Code
	QRIS  Kind = "qris"  // a QR code: Payment.QR
	Store Kind = "store" // a code for the cashier: Payment.Code
	Page  Kind = "page"  // a page of the gateway: Payment.URL
)

func (o Order) kind() Kind {
	if o.Kind != "" {
		return o.Kind
	}
	switch strings.ToLower(o.Method) {
	case "bca", "bni", "bri", "mandiri", "permata", "cimb", "bsi", "danamon", "muamalat", "bmi", "ocbc", "maybank":
		return VA
	case "qris":
		return QRIS
	case "alfamart", "indomaret", "alfamidi":
		return Store
	}
	return Page
}

func (o Order) item() string {
	if o.Item != "" {
		return o.Item
	}
	return o.ID
}

func (o Order) check() error {
	if o.ID == "" || o.Amount <= 0 {
		return errors.New("payment: the order needs an ID and an Amount above zero")
	}
	return nil
}

// Payment is a way to pay an order.
type Payment struct {
	ID        string // the gateway's own number; save it with the order
	Method    string // the gateway's name of the method
	Code      string // virtual account number or cashier code
	QR        string // text of the QR code
	URL       string // page of the gateway
	Token     string // Midtrans Snap token
	ExpiresAt *time.Time
	Raw       json.RawMessage // the gateway's answer, to keep for later questions
}

// Ref points at a payment.
type Ref struct {
	OrderID string // Order.ID
	ID      string // Payment.ID
}

// State is where a payment stands.
type State string

// States of a payment. Unknown also covers what needs a person to look, such
// as a card payment that Midtrans still checks for fraud.
const (
	Unknown  State = ""
	Pending  State = "pending"
	Paid     State = "paid"
	Expired  State = "expired"
	Failed   State = "failed"
	Refunded State = "refunded"
)

// Status is what the gateway says about a payment.
type Status struct {
	Ref
	State  State
	Detail string // the gateway's own word for it
	Method string
	Amount int64 // 0 when the gateway did not say
	Fee    int64 // part of Amount that the buyer pays on top, at Tripay
	PaidAt *time.Time
	Raw    json.RawMessage
}

// Covers reports whether the buyer paid this price, with or without the fee
// that Tripay may put on the buyer. Check it before you hand over the goods.
func (s Status) Covers(price int64) bool {
	return price > 0 && (s.Amount == price || (s.Fee > 0 && s.Amount-s.Fee == price))
}

var (
	// ErrNotConfigured means that the keys of the gateway are empty.
	ErrNotConfigured = errors.New("payment: the gateway has no keys in .env")
	// ErrNotFound means that the gateway does not know the payment (yet).
	ErrNotFound = errors.New("payment: the gateway does not know this payment")
	// ErrUnreachable means that the gateway could not be reached or did not
	// answer in time. After Create, the payment may exist all the same.
	ErrUnreachable = errors.New("payment: the gateway could not be reached")
	// ErrSignature means that a notice was not signed with our key.
	ErrSignature = errors.New("payment: the signature is wrong")
	// ErrNotice means that a notice could not be read.
	ErrNotice = errors.New("payment: the notice could not be read")
	// ErrMethod means that the gateway has no such payment method.
	ErrMethod = errors.New("payment: the gateway does not have this method")
)

// Refused is a request that the gateway turned down, with its own words.
type Refused struct {
	Gateway string
	Status  int
	Message string
}

func (e *Refused) Error() string {
	if e.Message == "" {
		return e.Gateway + ": HTTP " + strconv.Itoa(e.Status)
	}
	return e.Gateway + ": " + e.Message
}

// Open makes the gateway with this name from its keys in .env.
func Open(name string) (Gateway, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "tripay":
		return TripayFromEnv(), nil
	case "midtrans":
		return MidtransFromEnv(), nil
	case "ipaymu":
		return IPaymuFromEnv(), nil
	case "aidipay":
		return AidiPayFromEnv(), nil
	}
	return nil, fmt.Errorf("payment: unknown gateway %q, choose tripay, midtrans, ipaymu or aidipay", name)
}

var (
	mu     sync.RWMutex
	chosen Gateway
)

// Register opens PAYMENT_GATEWAY for Default. arves install payment calls it
// from app/providers/providers.go.
func Register(app *foundation.App) {
	name := config.Env("PAYMENT_GATEWAY", "tripay")
	g, err := Open(name)
	if err != nil {
		app.Logger.Error(err.Error())
		g = missing(name)
	}
	mu.Lock()
	chosen = g
	mu.Unlock()
}

// Default is the gateway from PAYMENT_GATEWAY.
func Default() Gateway {
	mu.RLock()
	defer mu.RUnlock()
	if chosen == nil {
		return missing("")
	}
	return chosen
}

// missing answers for a gateway that is not there.
type missing string

func (m missing) Name() string     { return string(m) }
func (m missing) Configured() bool { return false }
func (m missing) Create(context.Context, Order) (Payment, error) {
	return Payment{}, ErrNotConfigured
}
func (m missing) Status(context.Context, Ref) (Status, error) { return Status{}, ErrNotConfigured }
func (m missing) Notice(*http.Request, []byte) (Ref, error)   { return Ref{}, ErrSignature }

// ---- shared by the gateways ----

// defaultHTTP does not follow a redirect to another host, which would take
// the keys of the request with it.
var defaultHTTP = &http.Client{Timeout: 30 * time.Second, CheckRedirect: sameHost}

func sameHost(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
		return http.ErrUseLastResponse
	}
	return nil
}

// request sends JSON and reads at most 1 MB of the answer.
func request(ctx context.Context, c *http.Client, method, address string, payload any, header map[string]string) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		b, ok := payload.([]byte)
		if !ok {
			var err error
			if b, err = encode(payload); err != nil {
				return 0, nil, err
			}
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	if c == nil {
		c = defaultHTTP
	}
	res, err := c.Do(req) // #nosec G704 -- the address comes from the app's own settings, not from users
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the address, which may hold an order number
		}
		return 0, nil, fmt.Errorf("%w: %s: %w", ErrUnreachable, req.URL.Host, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return 0, nil, fmt.Errorf("%w: %s: %w", ErrUnreachable, req.URL.Host, err)
	}
	return res.StatusCode, raw, nil
}

func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b.Bytes()), nil
}

func env(name string) string { return strings.TrimSpace(config.Env(name, "")) }

// production reads NAME_IS_PRODUCTION; empty means look at the key.
func production(name string, fromKey bool) bool {
	switch strings.ToLower(env(name)) {
	case "1", "true", "yes":
		return true
	case "0", "false", "no":
		return false
	}
	return fromKey
}

func or(v, def string) string {
	if v != "" {
		return v
	}
	return def
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

var wib = time.FixedZone("WIB", 7*60*60)

// clock reads "2026-12-20 10:00:00", which the gateways write in WIB.
func clock(v string) *time.Time {
	v = strings.TrimSpace(v)
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, v, wib); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}

// Phone writes an Indonesian number as 62812..., the form the gateways want.
func Phone(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	p := b.String()
	switch {
	case p == "" || strings.HasPrefix(p, "62"):
		return p
	case strings.HasPrefix(p, "0"):
		return "62" + p[1:]
	}
	return "62" + p
}
