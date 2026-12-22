package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Tripay is Tripay closed payment (https://tripay.co.id/developer).
type Tripay struct {
	APIKey       string
	PrivateKey   string
	MerchantCode string
	BaseURL      string
	HTTP         *http.Client // default: 30 seconds
}

// TripayFromEnv reads TRIPAY_API_KEY, TRIPAY_PRIVATE_KEY and
// TRIPAY_MERCHANT_CODE. A key that starts with DEV- uses the sandbox;
// TRIPAY_IS_PRODUCTION (true or false) overrides that, and TRIPAY_BASE_URL
// overrides both.
func TripayFromEnv() *Tripay {
	t := &Tripay{APIKey: env("TRIPAY_API_KEY"), PrivateKey: env("TRIPAY_PRIVATE_KEY"), MerchantCode: env("TRIPAY_MERCHANT_CODE")}
	t.BaseURL = "https://tripay.co.id/api-sandbox"
	if production("TRIPAY_IS_PRODUCTION", !strings.HasPrefix(t.APIKey, "DEV-")) {
		t.BaseURL = "https://tripay.co.id/api"
	}
	t.BaseURL = strings.TrimRight(or(env("TRIPAY_BASE_URL"), t.BaseURL), "/")
	return t
}

// Name is "tripay".
func (t *Tripay) Name() string { return "tripay" }

// Configured reports whether all three keys are filled in.
func (t *Tripay) Configured() bool {
	return t.APIKey != "" && t.PrivateKey != "" && t.MerchantCode != ""
}

func (t *Tripay) sign(b []byte) string {
	m := hmac.New(sha256.New, []byte(t.PrivateKey))
	m.Write(b)
	return hex.EncodeToString(m.Sum(nil))
}

var tripayChannels = map[string]string{
	"bca": "BCAVA", "bni": "BNIVA", "bri": "BRIVA", "mandiri": "MANDIRIVA", "permata": "PERMATAVA",
	"cimb": "CIMBVA", "bsi": "BSIVA", "danamon": "DANAMONVA", "muamalat": "MUAMALATVA", "bmi": "MUAMALATVA",
	"ocbc": "OCBCVA", "maybank": "MYBVA",
}

func tripayChannel(method string) string {
	method = strings.TrimSpace(method)
	if ch, ok := tripayChannels[strings.ToLower(method)]; ok {
		return ch
	}
	return strings.ToUpper(method)
}

// tripayLimits are the shortest and longest time to pay in minutes, from the
// table "Daftar Channel & Biaya" of Tripay's documentation. Tripay refuses an
// expired_time outside them.
var tripayLimits = map[string][2]int{
	"QRIS": {10, 60}, "QRISC": {10, 1440}, "QRIS2": {10, 1440}, "QRIS_SHOPEEPAY": {10, 60},
	"PERMATAVA": {60, 4320}, "MANDIRIVA": {60, 4320},
	"BNIVA": {15, 1440}, "OTHERBANKVA": {15, 1440},
	"BCAVA": {15, 4320}, "CIMBVA": {15, 4320}, "OCBCVA": {15, 4320}, "DANAMONVA": {15, 4320}, "BCASVA": {15, 4320}, "JATIMVA": {15, 4320},
	"MUAMALATVA": {60, 180}, "BSIVA": {60, 180},
	"ALFAMART": {60, 1440}, "ALFAMIDI": {60, 1440}, "INDOMARET": {15, 4320},
	"OVO": {15, 4320}, "DANA": {15, 60}, "SHOPEEPAY": {15, 60},
}

// TripayExpiry keeps the time to pay within what Tripay accepts for a method.
// Zero means 24 hours. A channel that is not in Tripay's table, such as
// BRIVA, gets at most 24 hours.
func TripayExpiry(method string, want time.Duration) time.Duration {
	if want <= 0 {
		want = 24 * time.Hour
	}
	lim, ok := tripayLimits[tripayChannel(method)]
	if !ok {
		lim = [2]int{1, 1440}
	}
	return max(time.Duration(lim[0])*time.Minute, min(want, time.Duration(lim[1])*time.Minute))
}

// Create opens a closed payment for one method. Tripay needs the buyer's
// email.
func (t *Tripay) Create(ctx context.Context, o Order) (Payment, error) {
	if !t.Configured() {
		return Payment{}, ErrNotConfigured
	}
	if err := o.check(); err != nil {
		return Payment{}, err
	}
	if o.Method == "" {
		return Payment{}, ErrMethod
	}
	if o.Email == "" {
		return Payment{}, errors.New("payment: Tripay needs the buyer's email")
	}
	body := map[string]any{
		"method": tripayChannel(o.Method), "merchant_ref": o.ID, "amount": o.Amount,
		"customer_name": or(strings.TrimSpace(o.Name), "Pelanggan"), "customer_email": o.Email,
		"order_items":  []map[string]any{{"sku": o.ID, "name": o.item(), "price": o.Amount, "quantity": 1}},
		"expired_time": time.Now().Add(TripayExpiry(o.Method, o.Expires)).Unix(),
		"signature":    t.sign([]byte(t.MerchantCode + o.ID + strconv.FormatInt(o.Amount, 10))),
	}
	for k, v := range map[string]string{"customer_phone": Phone(o.Phone), "callback_url": o.NotifyURL, "return_url": o.ReturnURL} {
		if v != "" {
			body[k] = v
		}
	}
	d, err := t.call(ctx, http.MethodPost, "/transaction/create", body)
	if err != nil {
		return Payment{}, err
	}
	return Payment{ID: d.Reference, Method: d.Method, Code: d.PayCode, QR: d.QRString, URL: or(d.PayURL, d.CheckoutURL),
		ExpiresAt: unix(d.ExpiredTime), Raw: d.raw}, nil
}

// Status reads /transaction/detail for ref.ID.
func (t *Tripay) Status(ctx context.Context, ref Ref) (Status, error) {
	if !t.Configured() {
		return Status{}, ErrNotConfigured
	}
	if ref.ID == "" {
		return Status{}, ErrNotFound
	}
	d, err := t.call(ctx, http.MethodGet, "/transaction/detail?reference="+url.QueryEscape(ref.ID), nil)
	if err != nil {
		return Status{}, err
	}
	if !strings.EqualFold(d.Reference, ref.ID) || d.Status == "" {
		return Status{}, &Refused{Gateway: "Tripay", Message: "the answer is not about this payment"}
	}
	s := Status{Ref: Ref{OrderID: d.MerchantRef, ID: d.Reference}, Detail: strings.ToUpper(d.Status), Method: d.Method,
		Amount: whole(d.Amount), Fee: whole(d.FeeCustomer), PaidAt: unix(d.PaidAt), Raw: d.raw}
	switch s.Detail {
	case "PAID":
		s.State = Paid
	case "UNPAID":
		s.State = Pending
	case "EXPIRED":
		s.State = Expired
	case "FAILED":
		s.State = Failed
	case "REFUND":
		s.State = Refunded
	}
	return s, nil
}

// Notice reads a callback, signed in X-Callback-Signature.
func (t *Tripay) Notice(r *http.Request, body []byte) (Ref, error) {
	got := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Callback-Signature")))
	if t.PrivateKey == "" || !hmac.Equal([]byte(got), []byte(t.sign(body))) {
		return Ref{}, ErrSignature
	}
	var n struct {
		Reference   string `json:"reference"`
		MerchantRef string `json:"merchant_ref"`
	}
	if json.Unmarshal(body, &n) != nil || n.Reference == "" || n.MerchantRef == "" {
		return Ref{}, ErrNotice
	}
	return Ref{OrderID: n.MerchantRef, ID: n.Reference}, nil
}

type tripayData struct {
	Reference   string      `json:"reference"`
	MerchantRef string      `json:"merchant_ref"`
	Method      string      `json:"payment_method"`
	Status      string      `json:"status"`
	Amount      json.Number `json:"amount"`
	FeeCustomer json.Number `json:"fee_customer"`
	PayCode     string      `json:"pay_code"`
	PayURL      string      `json:"pay_url"`
	CheckoutURL string      `json:"checkout_url"`
	QRString    string      `json:"qr_string"`
	ExpiredTime json.Number `json:"expired_time"`
	PaidAt      json.Number `json:"paid_at"`
	raw         json.RawMessage
}

func (t *Tripay) call(ctx context.Context, method, path string, body any) (tripayData, error) {
	var d tripayData
	code, raw, err := request(ctx, t.HTTP, method, t.BaseURL+path, body, map[string]string{"Authorization": "Bearer " + t.APIKey})
	if err != nil {
		return d, err
	}
	if code == http.StatusNotFound && method == http.MethodGet {
		return d, ErrNotFound
	}
	var a struct {
		Success bool            `json:"success"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &a) != nil || !a.Success || code >= 300 {
		return d, &Refused{Gateway: "Tripay", Status: code, Message: a.Message}
	}
	if json.Unmarshal(a.Data, &d) != nil || d.Reference == "" {
		return d, &Refused{Gateway: "Tripay", Status: code, Message: "the answer could not be read"}
	}
	d.raw = a.Data
	return d, nil
}

func whole(n json.Number) int64 {
	f, _ := n.Float64()
	return int64(math.Round(f))
}

func unix(n json.Number) *time.Time {
	v, err := n.Int64()
	if err != nil || v <= 0 {
		return nil
	}
	t := time.Unix(v, 0).UTC()
	return &t
}
