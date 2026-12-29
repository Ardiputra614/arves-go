package payment

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newAidiPay(t *testing.T) (*AidiPay, *fake) {
	f := newFake(t)
	return &AidiPay{APIKey: "key", ProjectID: "MC-1", WebhookSecret: "secret", BaseURL: f.URL}, f
}

func aidipayNotice(a *AidiPay, path, body string, at time.Time) *http.Request {
	ts := strconv.FormatInt(at.Unix(), 10)
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("X-AidiPay-Signature", "t="+ts+",v1="+mac(a.WebhookSecret, ts+"."+body))
	return r
}

func TestAidiPayVA(t *testing.T) {
	a, f := newAidiPay(t)
	f.answers["POST /v1.0/transfer-va/create-va"] = `200 {"responseCode":"2002700","virtualAccountData":{"partnerServiceId":"   88899","customerNo":"123","virtualAccountNo":"   88899123","expiredDate":"2030-01-02T10:00:00+07:00"}}`
	p, err := a.Create(ctx, Order{ID: "INV-1", Amount: 150000, Method: "BANK_BRI", Name: "Budi <Santoso>"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Code != "88899123" || p.ID != "va|   88899|123|   88899123" || p.ExpiresAt == nil || p.ExpiresAt.Year() != 2030 {
		t.Fatalf("payment %+v", p)
	}
	if f.header.Get("Authorization") != "Bearer key" || f.header.Get("X-PROJECT-ID") != "MC-1" {
		t.Fatal("keys are not sent")
	}
	if f.body["virtualAccountName"] != "Budi Santoso" || f.body["virtualAccountTrxType"] != "c" ||
		f.body["totalAmount"].(map[string]any)["value"] != "150000.00" || f.body["additionalInfo"].(map[string]any)["channel"] != "BRI" {
		t.Fatalf("body %s", f.raw)
	}

	f.answers["POST /v1.0/transfer-va/inquiry-va"] = `200 {"responseCode":"2002600","virtualAccountData":{"virtualAccountNo":"   88899123","totalAmount":{"value":"150000.00"},"paidAmount":{"value":"150000.00"},"paymentFlagStatus":"00","trxDateTime":"2030-01-01T21:00:00+07:00"}}`
	s, err := a.Status(ctx, Ref{OrderID: "INV-1", ID: p.ID})
	if err != nil || s.State != Paid || !s.Covers(150000) || s.OrderID != "INV-1" || s.PaidAt == nil {
		t.Fatalf("status %+v %v", s, err)
	}
	if f.body["virtualAccountNo"] != "   88899123" || f.body["inquiryRequestId"] == "" {
		t.Fatalf("body %s", f.raw)
	}
	f.answers["POST /v1.0/transfer-va/inquiry-va"] = `200 {"responseCode":"2002600","virtualAccountData":{"virtualAccountNo":"999","paymentFlagStatus":"00"}}`
	if _, err := a.Status(ctx, Ref{ID: p.ID}); err == nil {
		t.Fatal("an answer about another account must be refused")
	}
}

func TestAidiPayQRISAndWallet(t *testing.T) {
	a, f := newAidiPay(t)
	f.answers["POST /v1.0/qr/qr-mpm-generate"] = `200 {"responseCode":"2004700","referenceNo":"Q1","qrContent":"000201"}`
	p, err := a.Create(ctx, Order{ID: "INV-2", Amount: 5000, Method: "qris"})
	if err != nil || !strings.HasPrefix(p.ID, "qr|") || !strings.HasSuffix(p.ID, "|Q1") || p.QR != "000201" || p.ExpiresAt == nil {
		t.Fatalf("payment %+v %v", p, err)
	}
	f.answers["POST /v1.0/qr/qr-mpm-query"] = `200 {"responseCode":"2005100","originalReferenceNo":"Q1","originalPartnerReferenceNo":"INV-2","latestTransactionStatus":"00","amount":{"value":"5000.00"}}`
	s, err := a.Status(ctx, Ref{OrderID: "INV-2", ID: p.ID})
	if err != nil || s.State != Paid || s.OrderID != "INV-2" || s.Amount != 5000 {
		t.Fatalf("status %+v %v", s, err)
	}
	if f.body["originalPartnerReferenceNo"] != "INV-2" || f.body["serviceCode"] != "54" || f.body["transactionDate"] == "" || f.body["originalReferenceNo"] != "Q1" {
		t.Fatalf("body %s", f.raw)
	}

	f.answers["POST /v1.0/emoney/payment-host-to-host"] = `200 {"responseCode":"2005400","referenceNo":"E1","webRedirectUrl":"https://pay.example/E1"}`
	p, err = a.Create(ctx, Order{ID: "INV-3", Amount: 7000, Method: "dana", Phone: "6281234", ReturnURL: "https://shop/x"})
	if err != nil || p.ID != "ew|E1" || p.URL != "https://pay.example/E1" {
		t.Fatalf("payment %+v %v", p, err)
	}
	if info := f.body["additionalInfo"].(map[string]any); info["channel"] != "DANA" || info["customerPhone"] != "081234" {
		t.Fatalf("body %s", f.raw)
	}
	f.answers["POST /v1.0/emoney/query-payment-status"] = `200 {"responseCode":"2005500","originalReferenceNo":"E1","latestTransactionStatus":"03"}`
	if s, err = a.Status(ctx, Ref{OrderID: "INV-3", ID: p.ID}); err != nil || s.State != Pending || s.OrderID != "INV-3" {
		t.Fatalf("status %+v %v", s, err)
	}
	if f.body["originalPartnerReferenceNo"] != "INV-3" || f.body["originalReferenceNo"] != "E1" {
		t.Fatalf("body %s", f.raw)
	}
	if _, err := a.Create(ctx, Order{ID: "INV-4", Amount: 1, Method: "alfamart"}); !errors.Is(err, ErrMethod) {
		t.Fatal(err)
	}
	f.answers["POST /v1.0/qr/qr-mpm-generate"] = `401 {"responseCode":"4014701","responseMessage":"Invalid key"}`
	var ref *Refused
	if _, err := a.Create(ctx, Order{ID: "INV-5", Amount: 1, Method: "qris"}); !errors.As(err, &ref) || ref.Message != "Invalid key" {
		t.Fatal(err)
	}
}

func TestAidiPayNotice(t *testing.T) {
	a, _ := newAidiPay(t)
	va := `{"partnerServiceId":" 8","customerNo":"1","virtualAccountNo":" 81","trxId":"INV-1"}`
	ref, err := a.Notice(aidipayNotice(a, "/w/v1.0/transfer-va/payment", va, time.Now()), []byte(va))
	if err != nil || ref.OrderID != "INV-1" || ref.ID != "va| 8|1| 81" {
		t.Fatalf("%+v %v", ref, err)
	}
	qr := `{"originalPartnerReferenceNo":"INV-2","originalReferenceNo":"R2"}`
	for path, want := range map[string]string{"/w/v1.0/qr/qr-mpm-notify": "qr|R2", "/w/v1.0/emoney/notify": "ew|R2"} {
		if ref, err = a.Notice(aidipayNotice(a, path, qr, time.Now()), []byte(qr)); err != nil || ref.ID != want {
			t.Fatalf("%+v %v", ref, err)
		}
	}
	own := `{"transaction_uuid":"u1","external_id":"INV-7","status":"PAID","payment_method":"QRIS","reference_no":"R7"}`
	if ref, err = a.Notice(aidipayNotice(a, "/w/v1.0/qr/qr-mpm-notify", own, time.Now()), []byte(own)); err != nil || ref.OrderID != "INV-7" || ref.ID != "qr|R7" {
		t.Fatalf("%+v %v", ref, err)
	}
	for name, r := range map[string]*http.Request{
		"old":      aidipayNotice(a, "/w", qr, time.Now().Add(-10*time.Minute)),
		"changed":  aidipayNotice(a, "/w", qr+" ", time.Now()),
		"unsigned": httptest.NewRequest(http.MethodPost, "/w", nil),
	} {
		if _, err := a.Notice(r, []byte(qr)); !errors.Is(err, ErrSignature) {
			t.Fatal(name, err)
		}
	}
}

func TestAidiPayChannels(t *testing.T) {
	a, f := newAidiPay(t)
	f.answers["GET /v1.0/payment/channels"] = `200 {"status":"success","data":[{"code":"BANK_BRI","name":"BRI VA","fee_admin":4250,"fee_type":"amount","health":1,"master_active":1,"project_active":1},{"code":"QRIS","name":"QRIS","fee_admin":0.7,"fee_type":"percentage","health":0,"master_active":1,"project_active":1},{"code":"VISA","name":"Kartu"}]}`
	c, err := a.Channels(ctx)
	if err != nil || len(c) != 2 || c[0].Code != "bri" || c[0].Kind != VA || c[0].FeeMerchant.Flat != 4250 || !c[0].Active ||
		c[1].FeeMerchant.Percent != 0.7 || c[1].Active {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestAidiPayCode(t *testing.T) {
	for in, want := range map[string]string{"BANK_BRI": "bri", "BRIVA": "bri", "MANDIRIVA": "mandiri", "QRIS2": "qris", "DANA": "dana", "alfamart": "alfamart"} {
		if got := AidiPayCode(in); got != want {
			t.Fatal(in, got)
		}
	}
}
