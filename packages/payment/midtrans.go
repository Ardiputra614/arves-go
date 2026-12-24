package payment

import (
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Midtrans pays virtual accounts (BCA, BNI, BRI, CIMB, Permata), QRIS and
// Alfamart or Indomaret through the Core API, so the number shows on your own
// page. Other methods go to Midtrans' page (Snap).
type Midtrans struct {
	ServerKey string
	APIURL    string
	SnapURL   string
	HTTP      *http.Client // default: 30 seconds
}

// MidtransFromEnv reads MIDTRANS_SERVER_KEY. A key that starts with SB- uses
// the sandbox; MIDTRANS_IS_PRODUCTION (true or false) overrides that, and
// MIDTRANS_API_URL and MIDTRANS_SNAP_URL override both.
func MidtransFromEnv() *Midtrans {
	m := &Midtrans{ServerKey: env("MIDTRANS_SERVER_KEY")}
	m.APIURL, m.SnapURL = "https://api.sandbox.midtrans.com", "https://app.sandbox.midtrans.com"
	if production("MIDTRANS_IS_PRODUCTION", !strings.HasPrefix(m.ServerKey, "SB-")) {
		m.APIURL, m.SnapURL = "https://api.midtrans.com", "https://app.midtrans.com"
	}
	m.APIURL = strings.TrimRight(or(env("MIDTRANS_API_URL"), m.APIURL), "/")
	m.SnapURL = strings.TrimRight(or(env("MIDTRANS_SNAP_URL"), m.SnapURL), "/")
	return m
}

// Name is "midtrans".
func (m *Midtrans) Name() string { return "midtrans" }

// Configured reports whether the server key is filled in.
func (m *Midtrans) Configured() bool { return m.ServerKey != "" }

func (m *Midtrans) call(ctx context.Context, method, address string, body any, notify string) (int, []byte, error) {
	h := map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(m.ServerKey+":"))}
	if notify != "" {
		// Replaces the Notification URL of the dashboard for this payment.
		h["X-Override-Notification"] = notify
	}
	return request(ctx, m.HTTP, method, address, body, h)
}

// Create charges the order, or opens a Snap page.
func (m *Midtrans) Create(ctx context.Context, o Order) (Payment, error) {
	if !m.Configured() {
		return Payment{}, ErrNotConfigured
	}
	if err := o.check(); err != nil {
		return Payment{}, err
	}
	if o.Expires <= 0 {
		o.Expires = 24 * time.Hour
	}
	body := map[string]any{
		"transaction_details": map[string]any{"order_id": o.ID, "gross_amount": o.Amount},
		"item_details":        []map[string]any{{"id": cut(o.ID, 50), "price": o.Amount, "quantity": 1, "name": cut(o.item(), 50)}},
	}
	buyer := map[string]any{}
	for k, v := range map[string]string{"first_name": cut(o.Name, 255), "email": o.Email, "phone": Phone(o.Phone)} {
		if v != "" {
			buyer[k] = v
		}
	}
	body["customer_details"] = buyer
	if m.core(o, body) {
		return m.charge(ctx, o, body)
	}
	return m.snap(ctx, o, body)
}

// core fills in the payment type for methods that show on your own page.
func (m *Midtrans) core(o Order, body map[string]any) bool {
	method := strings.ToLower(o.Method)
	switch o.kind() {
	case VA:
		switch method {
		case "bca", "bni", "bri", "cimb":
			body["payment_type"], body["bank_transfer"] = "bank_transfer", map[string]any{"bank": method}
		case "permata":
			body["payment_type"] = "permata"
		default:
			return false
		}
	case QRIS:
		body["payment_type"], body["qris"] = "qris", map[string]any{"acquirer": "gopay"}
	case Store:
		if method != "alfamart" && method != "indomaret" {
			return false
		}
		body["payment_type"], body["cstore"] = "cstore", map[string]any{"store": method, "message": cut(o.item(), 20)}
	default:
		return false
	}
	body["custom_expiry"] = map[string]any{"expiry_duration": int(o.Expires.Minutes()), "unit": "minute"}
	return true
}

func (m *Midtrans) charge(ctx context.Context, o Order, body map[string]any) (Payment, error) {
	code, raw, err := m.call(ctx, http.MethodPost, m.APIURL+"/v2/charge", body, o.NotifyURL)
	if err != nil {
		return Payment{}, err
	}
	var r struct {
		StatusCode    string `json:"status_code"`
		StatusMessage string `json:"status_message"`
		TransactionID string `json:"transaction_id"`
		PaymentType   string `json:"payment_type"`
		VANumbers     []struct {
			VANumber string `json:"va_number"`
		} `json:"va_numbers"`
		PermataVA   string `json:"permata_va_number"`
		PaymentCode string `json:"payment_code"`
		QRString    string `json:"qr_string"`
		ExpiryTime  string `json:"expiry_time"`
	}
	if json.Unmarshal(raw, &r) != nil || code >= 300 || (r.StatusCode != "201" && r.StatusCode != "200") || r.TransactionID == "" {
		return Payment{}, &Refused{Gateway: "Midtrans", Status: code, Message: strings.TrimSpace(r.StatusCode + " " + r.StatusMessage)}
	}
	p := Payment{ID: r.TransactionID, Method: r.PaymentType, Code: or(r.PermataVA, r.PaymentCode), QR: r.QRString, ExpiresAt: clock(r.ExpiryTime), Raw: raw}
	if len(r.VANumbers) > 0 {
		p.Code = r.VANumbers[0].VANumber
	}
	return p, nil
}

// snapMethods are the names of the methods on the Snap page.
var snapMethods = map[string]string{
	"gopay": "gopay", "shopeepay": "shopeepay", "mandiri": "echannel", "bca": "bca_va", "bni": "bni_va",
	"bri": "bri_va", "permata": "permata_va", "cimb": "cimb_va", "alfamart": "alfamart", "indomaret": "indomaret",
	"kredivo": "kredivo", "akulaku": "akulaku", "qris": "other_qris", "credit_card": "credit_card",
}

func (m *Midtrans) snap(ctx context.Context, o Order, body map[string]any) (Payment, error) {
	if o.ReturnURL != "" {
		body["callbacks"] = map[string]any{"finish": o.ReturnURL}
	}
	body["expiry"] = map[string]any{"unit": "minutes", "duration": int(o.Expires.Minutes())}
	method := strings.ToLower(o.Method)
	if name := snapMethods[method]; name != "" {
		body["enabled_payments"] = []string{name}
	} else if o.OnlyMethod {
		return Payment{}, ErrMethod
	}
	if method == "credit_card" {
		body["credit_card"] = map[string]any{"secure": true} // 3D Secure
	}
	p, err := m.openSnap(ctx, body, o.NotifyURL)
	if _, refused := err.(*Refused); refused && body["enabled_payments"] != nil && !o.OnlyMethod {
		// The method is not active in the Midtrans account: show every active
		// method, so the buyer can still pay.
		delete(body, "enabled_payments")
		p, err = m.openSnap(ctx, body, o.NotifyURL)
	}
	return p, err
}

func (m *Midtrans) openSnap(ctx context.Context, body map[string]any, notify string) (Payment, error) {
	code, raw, err := m.call(ctx, http.MethodPost, m.SnapURL+"/snap/v1/transactions", body, notify)
	if err != nil {
		return Payment{}, err
	}
	var r struct {
		Token    string   `json:"token"`
		URL      string   `json:"redirect_url"`
		Messages []string `json:"error_messages"`
	}
	if json.Unmarshal(raw, &r) != nil || code >= 300 || r.Token == "" || r.URL == "" {
		return Payment{}, &Refused{Gateway: "Midtrans", Status: code, Message: strings.Join(r.Messages, "; ")}
	}
	return Payment{Method: "snap", URL: r.URL, Token: r.Token, Raw: raw}, nil
}

// Status reads GET /v2/{order id}/status.
func (m *Midtrans) Status(ctx context.Context, ref Ref) (Status, error) {
	if !m.Configured() {
		return Status{}, ErrNotConfigured
	}
	if ref.OrderID == "" {
		return Status{}, ErrNotFound
	}
	code, raw, err := m.call(ctx, http.MethodGet, m.APIURL+"/v2/"+url.PathEscape(ref.OrderID)+"/status", nil, "")
	if err != nil {
		return Status{}, err
	}
	var r struct {
		StatusCode        string `json:"status_code"`
		StatusMessage     string `json:"status_message"`
		OrderID           string `json:"order_id"`
		TransactionID     string `json:"transaction_id"`
		TransactionStatus string `json:"transaction_status"`
		FraudStatus       string `json:"fraud_status"`
		PaymentType       string `json:"payment_type"`
		GrossAmount       string `json:"gross_amount"`
		SettlementTime    string `json:"settlement_time"`
	}
	bad := json.Unmarshal(raw, &r) != nil
	if code == http.StatusNotFound || r.StatusCode == "404" {
		return Status{}, ErrNotFound // also when the buyer has not opened the Snap page yet
	}
	amount, err := strconv.ParseFloat(strings.TrimSpace(r.GrossAmount), 64)
	if bad || err != nil || code >= 300 || r.TransactionStatus == "" {
		return Status{}, &Refused{Gateway: "Midtrans", Status: code, Message: strings.TrimSpace(r.StatusCode + " " + r.StatusMessage)}
	}
	return Status{Ref: Ref{OrderID: r.OrderID, ID: r.TransactionID}, State: midtransState(r.TransactionStatus, r.FraudStatus),
		Detail: r.TransactionStatus, Method: r.PaymentType, Amount: int64(math.Round(amount)), PaidAt: clock(r.SettlementTime), Raw: raw}, nil
}

func midtransState(status, fraud string) State {
	switch status {
	case "settlement":
		if fraud == "" || fraud == "accept" {
			return Paid
		}
	case "capture":
		if fraud == "accept" {
			return Paid
		}
		return Pending // waits for a decision in the Midtrans dashboard
	case "pending":
		return Pending
	case "expire":
		return Expired
	case "cancel", "deny", "failure":
		return Failed
	case "refund", "partial_refund", "chargeback", "partial_chargeback":
		return Refunded
	}
	return Unknown
}

// Notice reads an HTTP notification, signed in signature_key.
func (m *Midtrans) Notice(_ *http.Request, body []byte) (Ref, error) {
	var n struct {
		OrderID       string `json:"order_id"`
		StatusCode    string `json:"status_code"`
		GrossAmount   string `json:"gross_amount"`
		SignatureKey  string `json:"signature_key"`
		TransactionID string `json:"transaction_id"`
	}
	if json.Unmarshal(body, &n) != nil || n.OrderID == "" {
		return Ref{}, ErrNotice
	}
	h := sha512.Sum512([]byte(n.OrderID + n.StatusCode + n.GrossAmount + m.ServerKey))
	got := strings.ToLower(strings.TrimSpace(n.SignatureKey))
	if m.ServerKey == "" || subtle.ConstantTimeCompare([]byte(got), []byte(hex.EncodeToString(h[:]))) != 1 {
		return Ref{}, ErrSignature
	}
	return Ref{OrderID: n.OrderID, ID: n.TransactionID}, nil
}
