package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/router"
)

var ctx = context.Background()

// fake is a gateway's server. It answers by "METHOD /path" and keeps the
// last request.
type fake struct {
	*httptest.Server
	answers map[string]string // "POST /x" -> "200 {...}"
	body    map[string]any
	raw     []byte
	header  http.Header
	calls   []string
}

func newFake(t *testing.T) *fake {
	f := &fake{answers: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.RequestURI()
		f.calls = append(f.calls, key)
		f.raw, _ = io.ReadAll(r.Body)
		f.body = nil
		_ = json.Unmarshal(f.raw, &f.body)
		f.header = r.Header
		a, ok := f.answers[key]
		if !ok {
			w.WriteHeader(404)
			return
		}
		var code int
		_, _ = fmt.Sscanf(a, "%d", &code)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, a[4:])
	}))
	t.Cleanup(f.Close)
	return f
}

func mac(key, s string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

var order = Order{ID: "INV-1", Amount: 21140, Item: "Kaos & Topi", Method: "qris", Name: "Rina", Email: "rina@contoh.id", Phone: "0812-3456",
	NotifyURL: "https://toko.id/webhook/payment", ReturnURL: "https://toko.id/pesanan/INV-1"}

func TestTripay(t *testing.T) {
	f := newFake(t)
	g := &Tripay{APIKey: "DEV-K", PrivateKey: "PRIV", MerchantCode: "T1", BaseURL: f.URL}
	f.answers["POST /transaction/create"] = `200 {"success":true,"data":{"reference":"DEV-T1","merchant_ref":"INV-1","payment_method":"QRIS","status":"UNPAID","amount":21140,"qr_string":"0002","checkout_url":"https://tripay.co.id/checkout/DEV-T1","expired_time":4070908800}}`
	p, err := g.Create(ctx, order)
	if err != nil || p.ID != "DEV-T1" || p.QR != "0002" || p.URL == "" || p.ExpiresAt == nil || len(p.Raw) == 0 {
		t.Fatalf("%+v %v", p, err)
	}
	if f.body["signature"] != mac("PRIV", "T1INV-121140") || f.body["method"] != "QRIS" || f.body["callback_url"] != order.NotifyURL ||
		f.body["customer_phone"] != "628123456" || f.header.Get("Authorization") != "Bearer DEV-K" || !strings.Contains(string(f.raw), "Kaos & Topi") {
		t.Fatalf("request %s", f.raw)
	}
	if left := time.Until(time.Unix(int64(f.body["expired_time"].(float64)), 0)); left > time.Hour || left < 55*time.Minute {
		t.Fatalf("QRIS may be paid for an hour at most, got %v", left)
	}
	for o, want := range map[Order]error{{ID: "A", Amount: 1, Email: "a@b.c"}: ErrMethod, {ID: "A", Amount: 1, Method: "bca"}: nil, {Amount: 1, Method: "bca"}: nil, {ID: "A", Method: "bca"}: nil} {
		if _, err := g.Create(ctx, o); err == nil || want != nil && !errors.Is(err, want) {
			t.Errorf("%+v: %v", o, err)
		}
	}
	f.answers["POST /transaction/create"] = `400 {"success":false,"message":"Payment channel is not enabled"}`
	var no *Refused
	if _, err := g.Create(ctx, order); !errors.As(err, &no) || err.Error() != "Tripay: Payment channel is not enabled" {
		t.Fatal(err)
	}

	detail := "GET /transaction/detail?reference=DEV-T1"
	for word, state := range map[string]State{"PAID": Paid, "UNPAID": Pending, "EXPIRED": Expired, "FAILED": Failed, "REFUND": Refunded, "NEW": Unknown} {
		f.answers[detail] = `200 {"success":true,"data":{"reference":"DEV-T1","merchant_ref":"INV-1","status":"` + word + `","amount":25390,"fee_customer":4250,"paid_at":1766390400}}`
		s, err := g.Status(ctx, Ref{ID: "DEV-T1"})
		if err != nil || s.State != state || s.OrderID != "INV-1" || !s.Covers(21140) || !s.Covers(25390) || s.Covers(25000) || s.Covers(0) {
			t.Errorf("%s: %+v %v", word, s, err)
		}
	}
	if _, err := g.Status(ctx, Ref{ID: "DEV-T2"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	f.answers["GET /transaction/detail?reference=DEV-T3"] = f.answers[detail]
	if _, err := g.Status(ctx, Ref{ID: "DEV-T3"}); err == nil {
		t.Fatal("an answer about another payment was accepted")
	}
}

func TestTripayChannels(t *testing.T) {
	f := newFake(t)
	g := &Tripay{APIKey: "DEV-K", PrivateKey: "PRIV", MerchantCode: "T1", BaseURL: f.URL}
	list := "GET /merchant/payment-channel"
	f.answers[list] = `200 {"success":true,"data":[
	 {"group":"Virtual Account","code":"BCAVA","name":"BCA Virtual Account","fee_merchant":{"flat":5500,"percent":0},"fee_customer":{"flat":0,"percent":0},"icon_url":"https://assets.tripay.co.id/bca.png","active":true},
	 {"group":"E-Wallet","code":"QRIS2","name":"QRIS","fee_merchant":{"flat":750,"percent":"0.70"},"fee_customer":null,"icon_url":null,"active":true},
	 {"group":"Convenience Store","code":"INDOMARET","name":"Indomaret","fee_merchant":{"flat":null,"percent":""},"fee_customer":{"flat":3500,"percent":0},"active":false},
	 {"group":"E-Wallet","code":"OVO","name":"OVO","fee_merchant":{"flat":0,"percent":3},"active":true}]}`
	got, err := g.Channels(ctx)
	if err != nil || len(got) != 4 {
		t.Fatalf("%+v %v", got, err)
	}
	for i, k := range []Kind{VA, QRIS, Store, Page} {
		if got[i].Kind != k {
			t.Errorf("%s is %s, want %s", got[i].Code, got[i].Kind, k)
		}
	}
	if got[0].FeeMerchant.Flat != 5500 || got[0].Icon == "" || got[1].FeeMerchant != (Fee{750, 0.7}) || got[2].FeeCustomer.Flat != 3500 || got[2].Active {
		t.Fatalf("%+v", got)
	}
	if TripayCode("bca") != "BCAVA" || TripayCode("QRIS2") != "QRIS2" {
		t.Fatal("codes")
	}

	f.answers[list] = `200 {"success":true,"data":[{"code":"BCAVA","fee_merchant":{"flat":"banyak"}}]}`
	if _, err := g.Channels(ctx); err == nil {
		t.Fatal("a fee that is not a number was accepted")
	}
	f.answers[list] = `400 {"success":false,"message":"Invalid API Key"}`
	if _, err := g.Channels(ctx); err == nil || err.Error() != "Tripay: Invalid API Key" {
		t.Fatal(err)
	}
	if _, err := (&Tripay{}).Channels(ctx); !errors.Is(err, ErrNotConfigured) {
		t.Fatal(err)
	}
}

func TestTripayExpiry(t *testing.T) {
	day := 24 * time.Hour
	for _, c := range []struct {
		method    string
		want, got time.Duration
	}{{"qris", day, time.Hour}, {"bsi", 0, 3 * time.Hour}, {"bca", 9 * day, 3 * day}, {"bca", time.Minute, 15 * time.Minute}, {"bri", 3 * day, day}, {"QRISC", day, day}} {
		if got := TripayExpiry(c.method, c.want); got != c.got {
			t.Errorf("%s %v: %v", c.method, c.want, got)
		}
	}
}

func TestMidtrans(t *testing.T) {
	f := newFake(t)
	g := &Midtrans{ServerKey: "SB-K", APIURL: f.URL, SnapURL: f.URL}
	o := order
	o.Method = "bca"
	f.answers["POST /v2/charge"] = `200 {"status_code":"201","transaction_id":"tx1","payment_type":"bank_transfer","va_numbers":[{"bank":"bca","va_number":"8808"}],"expiry_time":"2026-12-23 10:00:00"}`
	p, err := g.Create(ctx, o)
	if err != nil || p.ID != "tx1" || p.Code != "8808" || p.ExpiresAt == nil || !p.ExpiresAt.Equal(time.Date(2026, 12, 23, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v %v", p, err)
	}
	if f.body["payment_type"] != "bank_transfer" || f.header.Get("X-Override-Notification") != o.NotifyURL || f.header.Get("Authorization") != "Basic U0ItSzo=" {
		t.Fatalf("%s %v", f.raw, f.header)
	}
	o.Method = "permata"
	f.answers["POST /v2/charge"] = `200 {"status_code":"201","transaction_id":"tx2","payment_type":"bank_transfer","permata_va_number":"77"}`
	if p, _ := g.Create(ctx, o); p.Code != "77" || f.body["payment_type"] != "permata" {
		t.Fatalf("%+v", p)
	}
	f.answers["POST /v2/charge"] = `200 {"status_code":"402","status_message":"Payment channel is not activated."}`
	if _, err := g.Create(ctx, o); err == nil || !strings.Contains(err.Error(), "not activated") {
		t.Fatal(err)
	}

	// Snap: one method, all methods as a fallback, and no fallback.
	f.answers["POST /snap/v1/transactions"] = `201 {"token":"tok","redirect_url":"https://app.sandbox.midtrans.com/snap/v4/tok"}`
	o.Method = "gopay"
	if p, err := g.Create(ctx, o); err != nil || p.Token != "tok" || p.URL == "" || fmt.Sprint(f.body["enabled_payments"]) != "[gopay]" {
		t.Fatalf("%+v %v %s", p, err, f.raw)
	}
	o.Method, o.OnlyMethod = "credit_card", true
	if _, err := g.Create(ctx, o); err != nil || fmt.Sprint(f.body["credit_card"]) != "map[secure:true]" {
		t.Fatalf("3D Secure must be on: %s %v", f.raw, err)
	}
	f.answers["POST /snap/v1/transactions"] = `400 {"error_messages":["payment channel is not activated"]}`
	f.calls = nil
	if _, err := g.Create(ctx, o); err == nil || len(f.calls) != 1 {
		t.Fatal("OnlyMethod must not try again with every method:", f.calls, err)
	}
	o.OnlyMethod, f.calls = false, nil
	if _, err := g.Create(ctx, o); err == nil || len(f.calls) != 2 || f.body["enabled_payments"] != nil {
		t.Fatal(f.calls, err)
	}

	for in, want := range map[[2]string]State{{"settlement", ""}: Paid, {"settlement", "accept"}: Paid, {"settlement", "deny"}: Unknown,
		{"capture", "accept"}: Paid, {"capture", "challenge"}: Pending, {"pending", ""}: Pending, {"expire", ""}: Expired,
		{"cancel", ""}: Failed, {"deny", "deny"}: Failed, {"failure", ""}: Failed, {"refund", ""}: Refunded, {"authorize", ""}: Unknown} {
		f.answers["GET /v2/INV-1/status"] = `200 {"status_code":"200","order_id":"INV-1","transaction_id":"tx1","transaction_status":"` + in[0] + `","fraud_status":"` + in[1] + `","gross_amount":"21140.00"}`
		if s, err := g.Status(ctx, Ref{OrderID: "INV-1"}); err != nil || s.State != want || !s.Covers(21140) || s.Detail != in[0] {
			t.Errorf("%v: %+v %v", in, s, err)
		}
	}
	f.answers["GET /v2/INV-1/status"] = `200 {"status_code":"404","status_message":"Transaction doesn't exist."}`
	if _, err := g.Status(ctx, Ref{OrderID: "INV-1"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestIPaymu(t *testing.T) {
	f := newFake(t)
	g := &IPaymu{VA: "VA", APIKey: "KEY", BaseURL: f.URL}
	o := order
	o.Method = "bca"
	f.answers["POST /payment/direct"] = `200 {"Status":200,"Data":{"TransactionId":77,"ReferenceId":"INV-1","PaymentNo":"8808","Expired":"2026-12-23 10:00:00"}}`
	p, err := g.Create(ctx, o)
	if err != nil || p.ID != "77" || p.Code != "8808" || p.ExpiresAt == nil {
		t.Fatalf("%+v %v", p, err)
	}
	sum := sha256.Sum256(f.raw)
	if f.header.Get("signature") != mac("KEY", "POST:VA:"+hex.EncodeToString(sum[:])+":KEY") || f.header.Get("va") != "VA" ||
		f.body["paymentMethod"] != "va" || f.body["paymentChannel"] != "bca" || f.body["expired"] != 24.0 || f.body["phone"] != "628123456" {
		t.Fatalf("%s %v", f.raw, f.header)
	}
	o.Method, o.Kind = "bank-lain", VA
	if _, err := g.Create(ctx, o); !errors.Is(err, ErrMethod) {
		t.Fatal(err)
	}
	o.Method, o.Kind = "dana", ""
	f.answers["POST /payment/"] = `200 {"Status":200,"Data":{"SessionID":"s1","Url":"https://sandbox.ipaymu.com/payment/s1"}}`
	if p, err := g.Create(ctx, o); err != nil || p.ID != "s1" || p.URL == "" || f.body["buyerName"] != "Rina" || f.body["returnUrl"] != o.ReturnURL {
		t.Fatalf("%+v %v", p, err)
	}
	for code, want := range map[string]State{"1": Paid, "6": Paid, "0": Pending, "7": Pending, "-2": Expired, "2": Failed, "4": Failed, "5": Failed, "3": Refunded, "null": Unknown} {
		f.answers["POST /transaction"] = `200 {"Status":200,"Data":{"Status":` + code + `,"StatusDesc":"x","ReferenceId":"INV-1","Amount":21140}}`
		if s, err := g.Status(ctx, Ref{ID: "77"}); err != nil || s.State != want || s.OrderID != "INV-1" || !s.Covers(21140) {
			t.Errorf("%s: %+v %v", code, s, err)
		}
	}
	f.answers["POST /transaction"] = `400 {"Status":400,"Message":"unauthorized signature"}`
	if _, err := g.Status(ctx, Ref{ID: "77"}); err == nil || err.Error() != "iPaymu: unauthorized signature" {
		t.Fatal(err)
	}
	if _, err := g.Status(ctx, Ref{ID: " "}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func notice(header, sig string) *http.Request {
	r := httptest.NewRequest("POST", "/webhook/payment", nil)
	if header != "" {
		r.Header.Set(header, sig)
	}
	return r
}

// Without our key nobody can send a notice, also when the key is not set.
func TestNoticeSignatures(t *testing.T) {
	tp, body := &Tripay{APIKey: "K", PrivateKey: "PRIV", MerchantCode: "T"}, `{"reference":"DEV-T1","merchant_ref":"INV-1","status":"PAID"}`
	if ref, err := tp.Notice(notice("X-Callback-Signature", strings.ToUpper(mac("PRIV", body))), []byte(body)); err != nil || ref != (Ref{"INV-1", "DEV-T1"}) {
		t.Fatal(ref, err)
	}
	for _, sig := range []string{"", "x", mac("", body), mac("PRIV", body+" ")} {
		if _, err := tp.Notice(notice("X-Callback-Signature", sig), []byte(body)); !errors.Is(err, ErrSignature) {
			t.Errorf("tripay accepted %q", sig)
		}
	}
	if _, err := (&Tripay{}).Notice(notice("X-Callback-Signature", mac("", body)), []byte(body)); !errors.Is(err, ErrSignature) {
		t.Error("tripay without a key accepted a notice")
	}

	mt := func(key string) string {
		h := sha512.Sum512([]byte("INV-1" + "200" + "21140.00" + key))
		return `{"order_id":"INV-1","status_code":"200","gross_amount":"21140.00","transaction_id":"tx1","signature_key":"` + hex.EncodeToString(h[:]) + `"}`
	}
	if ref, err := (&Midtrans{ServerKey: "SB-K"}).Notice(nil, []byte(mt("SB-K"))); err != nil || ref != (Ref{"INV-1", "tx1"}) {
		t.Fatal(ref, err)
	}
	for _, g := range []*Midtrans{{ServerKey: "lain"}, {}} {
		if _, err := g.Notice(nil, []byte(mt(""))); !errors.Is(err, ErrSignature) {
			t.Error("midtrans accepted a forged notice")
		}
	}

	ip, body := &IPaymu{VA: "VA", APIKey: "KEY"}, `trx_id=77&reference_id=INV-1&status=berhasil`
	good := mac("KEY", "POST:VA:"+body+":KEY")
	for _, h := range []string{"X-Signature", "signature", ""} {
		if ref, err := ip.Notice(notice(h, good), []byte(body)); err != nil || ref != (Ref{"INV-1", "77"}) {
			t.Fatal(h, ref, err)
		}
	}
	if ref, err := ip.Notice(notice("", ""), []byte(`{"trx_id":77,"reference_id":"INV-1"}`)); err != nil || ref.ID != "77" {
		t.Fatal(ref, err)
	}
	if _, err := ip.Notice(notice("X-Signature", "salah"), []byte(body)); !errors.Is(err, ErrSignature) {
		t.Error("ipaymu accepted a wrong signature")
	}
	ip.NeedSignature = true
	if _, err := ip.Notice(notice("", ""), []byte(body)); !errors.Is(err, ErrSignature) {
		t.Error("NeedSignature accepted an unsigned notice")
	}
	for _, bad := range []string{"", "{}", "a=b", "%zz"} {
		if _, err := (&IPaymu{VA: "VA", APIKey: "KEY"}).Notice(notice("", ""), []byte(bad)); !errors.Is(err, ErrNotice) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func testApp(t *testing.T) *foundation.App {
	t.Helper()
	cfg := config.App{Name: "Toko", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "id", Timezone: "UTC", Port: 8080}
	app, err := foundation.New(cfg, foundation.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

// The webhook believes only the gateway itself.
func TestWebhook(t *testing.T) {
	f := newFake(t)
	g := &Tripay{APIKey: "K", PrivateKey: "PRIV", MerchantCode: "T1", BaseURL: f.URL}
	var got []Status
	var fail error
	app := testApp(t)
	app.Stateless(foundation.StatelessOptions{}, func(r *router.Router) {
		r.Post("/webhook/payment", Webhook(g, func(_ context.Context, s Status) error { got = append(got, s); return fail }))
	})
	h := app.Handler()
	send := func(ref, order, key string) (int, string) {
		body := `{"reference":"` + ref + `","merchant_ref":"` + order + `","status":"PAID"}`
		r := httptest.NewRequest("POST", "/webhook/payment", strings.NewReader(body))
		r.Header.Set("X-Callback-Signature", mac(key, body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	state := func(word, order string) {
		f.answers["GET /transaction/detail?reference=DEV-T1"] = `200 {"success":true,"data":{"reference":"DEV-T1","merchant_ref":"` + order + `","status":"` + word + `","amount":21140}}`
	}

	state("UNPAID", "INV-1")
	if code, _ := send("DEV-T1", "INV-1", "palsu"); code != 401 || len(got)+len(f.calls) != 0 {
		t.Fatal("a forged notice went through", code, got, f.calls)
	}
	// The notice says PAID, Tripay says it is not.
	if code, _ := send("DEV-T1", "INV-1", "PRIV"); code != 200 || got[0].State != Pending {
		t.Fatal(code, got)
	}
	state("PAID", "INV-1")
	if code, body := send("DEV-T1", "INV-1", "PRIV"); code != 200 || got[1].State != Paid || !got[1].Covers(21140) || !strings.Contains(body, `"success":true`) {
		t.Fatal(code, body, got)
	}
	// Someone else's paid order cannot settle this one.
	state("PAID", "INV-MURAH")
	if code, _ := send("DEV-T1", "INV-1", "PRIV"); code != 400 || len(got) != 2 {
		t.Fatal(code, got)
	}
	if code, _ := send("DEV-X", "INV-1", "PRIV"); code != 200 || len(got) != 2 {
		t.Fatal("an unknown payment must be ignored", code, got)
	}
	if code, _ := send("", "INV-1", "PRIV"); code != 400 {
		t.Fatal(code)
	}
	f.answers["GET /transaction/detail?reference=DEV-T1"] = `500 {"success":false,"message":"Server error"}`
	if code, _ := send("DEV-T1", "INV-1", "PRIV"); code != 503 || len(got) != 2 {
		t.Fatal("Tripay must send it again later", code)
	}
	state("PAID", "INV-1")
	fail = errors.New("database is away")
	if code, body := send("DEV-T1", "INV-1", "PRIV"); code != 500 || strings.Contains(body, `"success":true`) {
		t.Fatal(code, body)
	}
}

func TestFromEnv(t *testing.T) {
	for _, k := range []string{"TRIPAY_API_KEY", "TRIPAY_IS_PRODUCTION", "TRIPAY_BASE_URL", "MIDTRANS_SERVER_KEY", "MIDTRANS_IS_PRODUCTION", "MIDTRANS_API_URL", "MIDTRANS_SNAP_URL",
		"IPAYMU_BASE_URL", "IPAYMU_IS_PRODUCTION", "APP_ENV", "PAYMENT_GATEWAY"} {
		t.Setenv(k, "")
	}
	for _, c := range [][3]string{{"DEV-x", "", "https://tripay.co.id/api-sandbox"}, {"x", "", "https://tripay.co.id/api"}, {"x", "false", "https://tripay.co.id/api-sandbox"}, {"DEV-x", "true", "https://tripay.co.id/api"}} {
		t.Setenv("TRIPAY_API_KEY", c[0])
		t.Setenv("TRIPAY_IS_PRODUCTION", c[1])
		if g := TripayFromEnv(); g.BaseURL != c[2] || g.Configured() {
			t.Errorf("%v: %s", c, g.BaseURL)
		}
	}
	t.Setenv("MIDTRANS_SERVER_KEY", "SB-x")
	if g := MidtransFromEnv(); !strings.Contains(g.APIURL+g.SnapURL, "api.sandbox") || !strings.Contains(g.SnapURL, "app.sandbox") {
		t.Error(g.APIURL, g.SnapURL)
	}
	t.Setenv("MIDTRANS_SERVER_KEY", "Mid-x")
	if g := MidtransFromEnv(); g.APIURL != "https://api.midtrans.com" || g.SnapURL != "https://app.midtrans.com" {
		t.Error(g.APIURL, g.SnapURL)
	}
	if g := IPaymuFromEnv(); !strings.Contains(g.BaseURL, "sandbox") {
		t.Error(g.BaseURL)
	}
	t.Setenv("APP_ENV", "production")
	if g := IPaymuFromEnv(); g.BaseURL != "https://my.ipaymu.com/api/v2" {
		t.Error(g.BaseURL)
	}

	if _, err := Default().Create(ctx, order); !errors.Is(err, ErrNotConfigured) {
		t.Error(err)
	}
	t.Setenv("PAYMENT_GATEWAY", "midtrans")
	Register(testApp(t))
	if Default().Name() != "midtrans" || !Default().Configured() {
		t.Error(Default().Name())
	}
	t.Setenv("PAYMENT_GATEWAY", "paypal")
	Register(testApp(t))
	if Default().Configured() {
		t.Error("an unknown gateway must not work")
	}
}

func TestUnreachable(t *testing.T) {
	f := newFake(t)
	f.Close()
	_, err := (&Midtrans{ServerKey: "K", APIURL: f.URL, SnapURL: f.URL}).Status(ctx, Ref{OrderID: "INV-RAHASIA"})
	if !errors.Is(err, ErrUnreachable) || strings.Contains(err.Error(), "RAHASIA") {
		t.Fatal(err)
	}
}

func TestPhone(t *testing.T) {
	for in, want := range map[string]string{"0812-34": "6281234", "+62 812 34": "6281234", "81234": "6281234", "": ""} {
		if got := Phone(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
