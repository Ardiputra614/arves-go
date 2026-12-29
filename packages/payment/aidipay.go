package payment

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// AidiPay is AidiPay's SNAP API (https://member.aidipay.com/docs): virtual
// accounts, QRIS and e-wallets.
//
// AidiPay has no single lookup for a payment, so Payment.ID also says which
// kind it is and holds what its status call needs. Save it with the order.
//
// Set the callback URL of the project at AidiPay to your own webhook path;
// AidiPay adds /v1.0/transfer-va/payment, /v1.0/qr/qr-mpm-notify or
// /v1.0/emoney/notify to it, so route all three.
type AidiPay struct {
	APIKey        string
	ProjectID     string // the merchant code, sent as X-PROJECT-ID
	WebhookSecret string // from the Webhook tab of the project
	BaseURL       string
	HTTP          *http.Client // default: 30 seconds
}

// AidiPayFromEnv reads AIDIPAY_API_KEY, AIDIPAY_PROJECT_ID and
// AIDIPAY_WEBHOOK_SECRET. It uses the sandbox until AIDIPAY_IS_PRODUCTION is
// true; AIDIPAY_BASE_URL overrides both.
func AidiPayFromEnv() *AidiPay {
	a := &AidiPay{APIKey: env("AIDIPAY_API_KEY"), ProjectID: env("AIDIPAY_PROJECT_ID"), WebhookSecret: env("AIDIPAY_WEBHOOK_SECRET")}
	a.BaseURL = "https://api.aidipay.com/sandbox"
	if production("AIDIPAY_IS_PRODUCTION", false) {
		a.BaseURL = "https://api.aidipay.com/prod"
	}
	a.BaseURL = strings.TrimRight(or(env("AIDIPAY_BASE_URL"), a.BaseURL), "/")
	return a
}

// Name is "aidipay".
func (a *AidiPay) Name() string { return "aidipay" }

// Configured reports whether the API key and the project ID are filled in.
// Notices also need WebhookSecret.
func (a *AidiPay) Configured() bool { return a.APIKey != "" && a.ProjectID != "" }

var aidipayBanks = map[string]string{
	"bca": "BCA", "bni": "BNI", "bri": "BRI", "mandiri": "MANDIRI", "permata": "PERMATA", "bsi": "BSI",
	"muamalat": "MUAMALAT", "bmi": "MUAMALAT", "cimb": "CIMB", "sinarmas": "SINARMAS", "bnc": "BNC",
}

var aidipayWallets = map[string]string{"dana": "DANA", "ovo": "OVO", "shopeepay": "SHOPEEPAY", "linkaja": "LINKAJA", "gopay": "GOPAY"}

// AidiPayCode is this package's own word for a method: BANK_BRI and Tripay's
// BRIVA are bri, and QRIS2 is qris. A shop that changes gateway can keep its
// list of methods.
func AidiPayCode(method string) string {
	m := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(method)), "bank_")
	if bank := strings.TrimSuffix(m, "va"); aidipayBanks[bank] != "" {
		return bank
	}
	if strings.HasPrefix(m, "qris") {
		return "qris"
	}
	return m
}

type money struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

func rupiah(n int64) money { return money{Value: strconv.FormatInt(n, 10) + ".00", Currency: "IDR"} }

func (m money) whole() int64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(m.Value), 64)
	return int64(math.Round(f))
}

// aidipayName keeps a name within what a virtual account takes: 5 to 24
// letters, digits, spaces, "_" or "-".
func aidipayName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == '_' || r == '-' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return r
		}
		return -1
	}, s)
	s = strings.TrimSpace(cut(strings.Join(strings.Fields(s), " "), 24))
	if len(s) < 5 {
		return "Pelanggan"
	}
	return s
}

// local writes a phone number as 0812..., the form AidiPay's examples use.
func local(phone string) string {
	p := Phone(phone)
	if strings.HasPrefix(p, "62") {
		return "0" + p[2:]
	}
	return p
}

// Create opens a virtual account, a dynamic QRIS or an e-wallet payment,
// depending on o.Method. Other methods answer ErrMethod. The time to pay is
// 24 hours, and 1 hour for e-wallets, when o.Expires is zero.
func (a *AidiPay) Create(ctx context.Context, o Order) (Payment, error) {
	if !a.Configured() {
		return Payment{}, ErrNotConfigured
	}
	if err := o.check(); err != nil {
		return Payment{}, err
	}
	method := AidiPayCode(o.Method)
	bank, wallet := aidipayBanks[method], aidipayWallets[method]
	ttl := o.Expires
	if ttl <= 0 {
		ttl = 24 * time.Hour
		if wallet != "" {
			ttl = time.Hour
		}
	}
	ttl = max(2*time.Minute, min(ttl, 89*24*time.Hour))
	expires := time.Now().Add(ttl).In(wib)
	until := expires.Format("2006-01-02T15:04:05-07:00")
	p := Payment{Method: method}
	switch {
	case bank != "":
		var d struct {
			Data struct {
				PartnerServiceID string `json:"partnerServiceId"`
				CustomerNo       string `json:"customerNo"`
				Number           string `json:"virtualAccountNo"`
				Expired          string `json:"expiredDate"`
			} `json:"virtualAccountData"`
		}
		raw, err := a.call(ctx, http.MethodPost, "/v1.0/transfer-va/create-va", map[string]any{
			"virtualAccountName": aidipayName(o.Name), "trxId": o.ID, "totalAmount": rupiah(o.Amount),
			"virtualAccountTrxType": "c", "expiredDate": until, "additionalInfo": map[string]any{"channel": bank},
		}, &d)
		if err != nil {
			return Payment{}, err
		}
		v := d.Data
		if strings.TrimSpace(v.Number) == "" {
			return Payment{}, &Refused{Gateway: "AidiPay", Message: "the answer has no virtual account number"}
		}
		p.ID = strings.Join([]string{"va", v.PartnerServiceID, v.CustomerNo, v.Number}, "|")
		p.Code, p.Raw = strings.TrimSpace(v.Number), raw
		if t := clock(v.Expired); t != nil {
			p.ExpiresAt = t
		}
	case method == "qris":
		var d struct {
			Reference string `json:"referenceNo"`
			QR        string `json:"qrContent"`
			Valid     string `json:"validityPeriod"`
		}
		raw, err := a.call(ctx, http.MethodPost, "/v1.0/qr/qr-mpm-generate", map[string]any{
			"partnerReferenceNo": o.ID, "amount": rupiah(o.Amount), "validityPeriod": until,
			"additionalInfo": map[string]any{"isStatic": false},
		}, &d)
		if err != nil {
			return Payment{}, err
		}
		if d.Reference == "" || d.QR == "" {
			return Payment{}, &Refused{Gateway: "AidiPay", Message: "the answer has no QR code"}
		}
		// The status call also wants the date of the payment; the reference
		// stays last.
		p.ID, p.QR, p.Raw = "qr|"+time.Now().In(wib).Format(aidipayDate)+"|"+d.Reference, d.QR, raw
		if t := clock(d.Valid); t != nil {
			p.ExpiresAt = t
		}
	case wallet != "":
		if Phone(o.Phone) == "" {
			return Payment{}, errors.New("payment: an AidiPay e-wallet needs the buyer's phone")
		}
		var d struct {
			Reference string `json:"referenceNo"`
			Web       string `json:"webRedirectUrl"`
			Deeplink  string `json:"deeplinkUrl"`
		}
		body := map[string]any{
			"partnerReferenceNo": o.ID, "amount": rupiah(o.Amount),
			"additionalInfo": map[string]any{"channel": wallet, "customerPhone": local(o.Phone),
				"customerName": or(strings.TrimSpace(o.Name), "Pelanggan"), "expiredDate": until},
		}
		if o.ReturnURL != "" {
			body["urlParam"] = []map[string]any{{"url": o.ReturnURL, "type": "PAY_RETURN", "isDeeplink": "N"}}
		}
		raw, err := a.call(ctx, http.MethodPost, "/v1.0/emoney/payment-host-to-host", body, &d)
		if err != nil {
			return Payment{}, err
		}
		if d.Reference == "" {
			return Payment{}, &Refused{Gateway: "AidiPay", Message: "the answer has no reference number"}
		}
		p.ID, p.URL, p.Raw = "ew|"+d.Reference, or(d.Web, d.Deeplink), raw
	default:
		return Payment{}, ErrMethod
	}
	if p.ExpiresAt == nil {
		t := expires.UTC()
		p.ExpiresAt = &t
	}
	return p, nil
}

const aidipayDate = "2006-01-02T15:04:05-07:00"

// snapState reads latestTransactionStatus of the SNAP standard.
func snapState(code, desc string) State {
	if strings.Contains(strings.ToUpper(desc), "EXPIRE") {
		return Expired
	}
	switch code {
	case "00":
		return Paid
	case "01", "02", "03":
		return Pending
	case "04":
		return Refunded
	case "05", "06":
		return Failed
	}
	return Unknown
}

// Status asks AidiPay about ref.ID (Payment.ID). The answer about a virtual
// account does not name the order, so ref.OrderID comes back as it is; keep
// Payment.ID with the order and check that they belong together. QRIS and
// e-wallet need ref.OrderID, because AidiPay asks for it.
func (a *AidiPay) Status(ctx context.Context, ref Ref) (Status, error) {
	if !a.Configured() {
		return Status{}, ErrNotConfigured
	}
	part := strings.Split(ref.ID, "|")
	foreign := &Refused{Gateway: "AidiPay", Message: "the answer is not about this payment"}
	switch {
	case len(part) == 4 && part[0] == "va":
		var d struct {
			Data struct {
				Number string `json:"virtualAccountNo"`
				Total  money  `json:"totalAmount"`
				Paid   money  `json:"paidAmount"`
				Flag   string `json:"paymentFlagStatus"`
				At     string `json:"trxDateTime"`
			} `json:"virtualAccountData"`
		}
		id := make([]byte, 16)
		if _, err := rand.Read(id); err != nil {
			return Status{}, err
		}
		raw, err := a.call(ctx, http.MethodPost, "/v1.0/transfer-va/inquiry-va", map[string]any{
			"partnerServiceId": part[1], "customerNo": part[2], "virtualAccountNo": part[3], "inquiryRequestId": hex.EncodeToString(id),
		}, &d)
		if err != nil {
			return Status{}, err
		}
		v := d.Data
		if strings.TrimSpace(v.Number) != strings.TrimSpace(part[3]) {
			return Status{}, foreign
		}
		s := Status{Ref: ref, Detail: v.Flag, Method: "va", Amount: v.Total.whole(), Raw: raw}
		switch v.Flag {
		case "00":
			s.State, s.PaidAt = Paid, clock(v.At)
			if n := v.Paid.whole(); n > 0 {
				s.Amount = n
			}
		case "01":
			s.State = Pending
		case "02":
			s.State = Expired
		}
		return s, nil
	case (len(part) == 3 && part[0] == "qr") || (len(part) == 2 && (part[0] == "qr" || part[0] == "ew")):
		reference := part[len(part)-1]
		query := map[string]any{"originalReferenceNo": reference, "originalPartnerReferenceNo": ref.OrderID}
		path := "/v1.0/emoney/query-payment-status"
		if part[0] == "qr" {
			path = "/v1.0/qr/qr-mpm-query"
			date := time.Now().In(wib).Format(aidipayDate) // a notice has no date
			if len(part) == 3 {
				date = part[1]
			}
			query["serviceCode"], query["transactionDate"] = "54", date
		}
		var d struct {
			Reference string `json:"originalReferenceNo"`
			Order     string `json:"originalPartnerReferenceNo"`
			Code      string `json:"latestTransactionStatus"`
			Desc      string `json:"transactionStatusDesc"`
			Amount    money  `json:"amount"`
			At        string `json:"paidTime"`
		}
		raw, err := a.call(ctx, http.MethodPost, path, query, &d)
		if err != nil {
			return Status{}, err
		}
		if d.Reference != reference {
			return Status{}, foreign
		}
		s := Status{Ref: Ref{OrderID: or(d.Order, ref.OrderID), ID: ref.ID}, State: snapState(d.Code, d.Desc),
			Detail: strings.TrimSpace(d.Code + " " + d.Desc), Method: part[0], Amount: d.Amount.whole(), Raw: raw}
		if s.State == Paid {
			s.PaidAt = clock(d.At)
		}
		return s, nil
	}
	return Status{}, ErrNotFound
}

// Verify checks X-AidiPay-Signature ("t=<unix>,v1=<hex>", HMAC-SHA256 of
// t.body with the webhook secret, at most 5 minutes old). PPOB callbacks are
// signed the same way.
func (a *AidiPay) Verify(r *http.Request, body []byte) error {
	var ts, got string
	for _, p := range strings.Split(r.Header.Get("X-AidiPay-Signature"), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			got = strings.ToLower(v)
		}
	}
	at, err := strconv.ParseInt(ts, 10, 64)
	if a.WebhookSecret == "" || err != nil || got == "" || time.Since(time.Unix(at, 0)).Abs() > 5*time.Minute {
		return ErrSignature
	}
	m := hmac.New(sha256.New, []byte(a.WebhookSecret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	if !hmac.Equal([]byte(got), []byte(hex.EncodeToString(m.Sum(nil)))) {
		return ErrSignature
	}
	return nil
}

// Notice reads a payment callback, in the SNAP form or in AidiPay's own form
// (external_id and status). The request path tells an e-wallet notice from a
// QRIS notice, which look alike. When a notice in AidiPay's own form does not
// hold the reference of the payment, Ref.ID is "": look the order up by
// Ref.OrderID and ask Status with the Payment.ID that you saved.
func (a *AidiPay) Notice(r *http.Request, body []byte) (Ref, error) {
	if err := a.Verify(r, body); err != nil {
		return Ref{}, err
	}
	var n struct {
		PartnerServiceID string `json:"partnerServiceId"`
		CustomerNo       string `json:"customerNo"`
		Number           string `json:"virtualAccountNo"`
		TrxID            string `json:"trxId"`
		Order            string `json:"originalPartnerReferenceNo"`
		Reference        string `json:"originalReferenceNo"`
		External         string `json:"external_id"`
		MerchantRef      string `json:"merchant_ref"`
		Status           string `json:"status"`
		Own              string `json:"reference_no"`
		Kind             string `json:"payment_method"`
		Extra            struct {
			PartnerServiceID string `json:"partner_service_id"`
			CustomerNo       string `json:"customer_no"`
			Number           string `json:"virtual_account_no"`
		} `json:"additional_data"`
	}
	if json.Unmarshal(body, &n) != nil {
		return Ref{}, ErrNotice
	}
	if n.Number != "" && n.TrxID != "" {
		return Ref{OrderID: n.TrxID, ID: strings.Join([]string{"va", n.PartnerServiceID, n.CustomerNo, n.Number}, "|")}, nil
	}
	if own := or(n.External, n.MerchantRef); n.Order == "" && own != "" && n.Status != "" {
		ref := Ref{OrderID: own}
		switch x := n.Extra; {
		case n.Kind == "QRIS" && n.Own != "":
			ref.ID = "qr|" + n.Own
		case n.Kind == "EWALLET" && n.Own != "":
			ref.ID = "ew|" + n.Own
		case x.PartnerServiceID != "" && x.CustomerNo != "" && x.Number != "":
			ref.ID = strings.Join([]string{"va", x.PartnerServiceID, x.CustomerNo, x.Number}, "|")
		}
		return ref, nil
	}
	if n.Order == "" || n.Reference == "" {
		return Ref{}, ErrNotice
	}
	kind := "qr|"
	if strings.HasSuffix(strings.TrimRight(r.URL.Path, "/"), "/emoney/notify") {
		kind = "ew|"
	}
	return Ref{OrderID: n.Order, ID: kind + n.Reference}, nil
}

// Channels lists the methods that are switched on for the project and that
// Create can open. The fees are what AidiPay takes from you.
func (a *AidiPay) Channels(ctx context.Context) ([]Channel, error) {
	if !a.Configured() {
		return nil, ErrNotConfigured
	}
	var d struct {
		Data []struct {
			Category string  `json:"category_code"`
			Name     string  `json:"name"`
			Code     string  `json:"code"`
			Icon     string  `json:"icon"`
			Fee      float64 `json:"fee_admin"`
			FeeType  string  `json:"fee_type"`
			Health   int     `json:"health"`
			Master   int     `json:"master_active"`
			Project  int     `json:"project_active"`
		} `json:"data"`
	}
	if _, err := a.call(ctx, http.MethodGet, "/v1.0/payment/channels", nil, &d); err != nil {
		return nil, err
	}
	out := make([]Channel, 0, len(d.Data))
	for _, r := range d.Data {
		method := AidiPayCode(r.Code)
		c := Channel{Code: method, Name: r.Name, Icon: r.Icon, Active: r.Health == 1 && r.Master == 1 && r.Project == 1}
		switch {
		case method == "qris":
			c.Kind, c.Group = QRIS, "QRIS"
		case aidipayBanks[method] != "":
			c.Kind, c.Group = VA, "Virtual Account"
		case aidipayWallets[method] != "":
			c.Kind, c.Group = Page, "E-Wallet"
		default:
			continue
		}
		if r.FeeType == "percentage" {
			c.FeeMerchant.Percent = r.Fee
		} else {
			c.FeeMerchant.Flat = r.Fee
		}
		out = append(out, c)
	}
	return out, nil
}

// call sends a request with the keys and reads the answer into out.
func (a *AidiPay) call(ctx context.Context, method, path string, body, out any) (json.RawMessage, error) {
	code, raw, err := request(ctx, a.HTTP, method, a.BaseURL+path, body,
		map[string]string{"Authorization": "Bearer " + a.APIKey, "X-PROJECT-ID": a.ProjectID})
	if err != nil {
		return nil, err
	}
	var e struct {
		Code    string `json:"responseCode"`
		Message string `json:"responseMessage"`
		Status  string `json:"status"`
		Text    string `json:"message"`
	}
	bad := json.Unmarshal(raw, &e) != nil
	if code == http.StatusNotFound && !bad && e.Code != "" {
		return nil, ErrNotFound
	}
	if bad || code >= 300 || (e.Code != "" && !strings.HasPrefix(e.Code, "20")) || e.Status == "error" {
		return nil, &Refused{Gateway: "AidiPay", Status: code, Message: or(e.Message, e.Text)}
	}
	if json.Unmarshal(raw, out) != nil {
		return nil, &Refused{Gateway: "AidiPay", Status: code, Message: "the answer could not be read"}
	}
	return raw, nil
}
