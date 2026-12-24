package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Ardiputra614/arves-go/config"
)

// IPaymu is iPaymu API v2.
type IPaymu struct {
	VA      string
	APIKey  string
	BaseURL string
	// NeedSignature refuses notices without a signature. iPaymu does not sign
	// every notice, and Status is asked in any case, so it is off by default.
	NeedSignature bool
	HTTP          *http.Client // default: 30 seconds
}

// IPaymuFromEnv reads IPAYMU_VA and IPAYMU_API_KEY. The keys do not show
// whether they are for the sandbox, so IPAYMU_IS_PRODUCTION decides; when it
// is empty, APP_ENV=production means production. IPAYMU_BASE_URL overrides
// both, and IPAYMU_NEED_SIGNATURE=true sets NeedSignature.
func IPaymuFromEnv() *IPaymu {
	p := &IPaymu{VA: env("IPAYMU_VA"), APIKey: env("IPAYMU_API_KEY"), NeedSignature: production("IPAYMU_NEED_SIGNATURE", false)}
	p.BaseURL = "https://sandbox.ipaymu.com/api/v2"
	live := strings.EqualFold(config.Env("APP_ENV", ""), "production")
	if production("IPAYMU_IS_PRODUCTION", live) {
		p.BaseURL = "https://my.ipaymu.com/api/v2"
	}
	p.BaseURL = strings.TrimRight(or(env("IPAYMU_BASE_URL"), p.BaseURL), "/")
	return p
}

// Name is "ipaymu".
func (p *IPaymu) Name() string { return "ipaymu" }

// Configured reports whether the VA and API key are filled in.
func (p *IPaymu) Configured() bool { return p.VA != "" && p.APIKey != "" }

func (p *IPaymu) mac(s string) string {
	m := hmac.New(sha256.New, []byte(p.APIKey))
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

// ipaymuData is the "Data" part of an answer; its values change type.
type ipaymuData map[string]any

func (d ipaymuData) text(keys ...string) string {
	for _, k := range keys {
		switch v := d[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case float64:
			return strconv.FormatInt(int64(math.Round(v)), 10)
		}
	}
	return ""
}

func (p *IPaymu) call(ctx context.Context, path string, body any) (ipaymuData, json.RawMessage, error) {
	if !p.Configured() {
		return nil, nil, ErrNotConfigured
	}
	b, err := encode(body)
	if err != nil {
		return nil, nil, err
	}
	sum := sha256.Sum256(b)
	code, raw, err := request(ctx, p.HTTP, http.MethodPost, p.BaseURL+path, b, map[string]string{
		"va": p.VA, "signature": p.mac("POST:" + p.VA + ":" + hex.EncodeToString(sum[:]) + ":" + p.APIKey),
	})
	if err != nil {
		return nil, nil, err
	}
	var a struct {
		Message string          `json:"Message"`
		Data    json.RawMessage `json:"Data"`
	}
	var d ipaymuData
	if json.Unmarshal(raw, &a) != nil || code != http.StatusOK {
		return nil, nil, &Refused{Gateway: "iPaymu", Status: code, Message: a.Message}
	}
	if json.Unmarshal(a.Data, &d) != nil {
		return nil, nil, &Refused{Gateway: "iPaymu", Status: code, Message: "the answer could not be read"}
	}
	return d, a.Data, nil
}

var ipaymuChannels = map[string]bool{
	"bag": true, "bca": true, "bni": true, "bpd_bali": true, "bri": true, "bmi": true, "bsi": true, "mandiri": true,
	"permata": true, "cimb": true, "danamon": true, "qris": true, "gopay": true, "shopeepay": true, "dana": true,
	"ovo": true, "alfamart": true, "indomaret": true, "kredivo": true, "akulaku": true,
}

// Create pays virtual accounts, QRIS and stores directly, so the number shows
// on your own page. Other methods go to iPaymu's page.
func (p *IPaymu) Create(ctx context.Context, o Order) (Payment, error) {
	if !p.Configured() {
		return Payment{}, ErrNotConfigured
	}
	if err := o.check(); err != nil {
		return Payment{}, err
	}
	channel := strings.ToLower(strings.TrimSpace(o.Method))
	known := ipaymuChannels[channel]
	body := map[string]any{
		"referenceId": o.ID, "notifyUrl": o.NotifyURL,
		"product": []string{o.item()}, "qty": []int{1}, "price": []int64{o.Amount},
	}
	path := "/payment/direct"
	kind := o.kind()
	if kind == Page {
		path = "/payment/"
		body["buyerName"], body["buyerPhone"] = o.Name, Phone(o.Phone)
		body["returnUrl"], body["cancelUrl"] = o.ReturnURL, o.ReturnURL
		body["paymentMethod"] = "redirect"
		if known {
			body["paymentChannel"] = channel
		}
		if o.Email != "" {
			body["buyerEmail"] = o.Email
		}
	} else {
		body["name"], body["phone"], body["amount"] = o.Name, Phone(o.Phone), o.Amount
		if o.Email != "" {
			body["email"] = o.Email
		}
		if kind == QRIS {
			body["paymentMethod"], body["paymentChannel"] = "qris", "mpm"
		} else {
			if !known {
				return Payment{}, ErrMethod
			}
			body["paymentMethod"], body["paymentChannel"] = map[Kind]string{VA: "va", Store: "cstore"}[kind], channel
			hours := 24
			if o.Expires > 0 {
				hours = max(1, int(o.Expires.Hours()))
			}
			body["expired"], body["expiredType"] = hours, "hours"
		}
	}
	d, raw, err := p.call(ctx, path, body)
	if err != nil {
		return Payment{}, err
	}
	return Payment{ID: d.text("TransactionId", "SessionID", "SessionId"), Method: channel, Code: d.text("PaymentNo"), QR: d.text("QrString"),
		URL: d.text("Url"), ExpiresAt: clock(d.text("Expired")), Raw: raw}, nil
}

// Status reads POST /transaction for ref.ID, which is the trx_id of the
// notice or the Payment.ID of a payment on your own page.
func (p *IPaymu) Status(ctx context.Context, ref Ref) (Status, error) {
	if !p.Configured() {
		return Status{}, ErrNotConfigured
	}
	if strings.TrimSpace(ref.ID) == "" {
		return Status{}, ErrNotFound
	}
	d, raw, err := p.call(ctx, "/transaction", map[string]any{"transactionId": ref.ID})
	if err != nil {
		return Status{}, err
	}
	s := Status{Ref: Ref{OrderID: d.text("ReferenceId"), ID: ref.ID}, Detail: d.text("StatusDesc"), Raw: raw}
	if n, err := strconv.ParseFloat(d.text("Amount", "Total"), 64); err == nil {
		s.Amount = int64(math.Round(n))
	}
	switch d.text("Status") {
	case "1", "6": // paid, and paid but not settled to us yet
		s.State = Paid
	case "0", "7": // pending, escrow
		s.State = Pending
	case "-2":
		s.State = Expired
	case "2", "4", "5":
		s.State = Failed
	case "3":
		s.State = Refunded
	}
	return s, nil
}

// Notice reads a callback, sent as JSON or as a form. A signature that is
// there must be right.
func (p *IPaymu) Notice(r *http.Request, body []byte) (Ref, error) {
	got := strings.ToLower(strings.TrimSpace(or(r.Header.Get("X-Signature"), r.Header.Get("signature"))))
	if !p.Configured() || got == "" && p.NeedSignature ||
		got != "" && !hmac.Equal([]byte(got), []byte(p.mac("POST:"+p.VA+":"+string(body)+":"+p.APIKey))) {
		return Ref{}, ErrSignature
	}
	d := ipaymuData{}
	if json.Unmarshal(body, &d) != nil {
		form, err := url.ParseQuery(string(body))
		if err != nil {
			return Ref{}, ErrNotice
		}
		d = ipaymuData{}
		for k := range form {
			d[k] = form.Get(k)
		}
	}
	ref := Ref{OrderID: d.text("reference_id"), ID: d.text("trx_id")}
	if ref.OrderID == "" || ref.ID == "" {
		return Ref{}, ErrNotice
	}
	return ref, nil
}
