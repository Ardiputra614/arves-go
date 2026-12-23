package web_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/errs"
	"github.com/Ardiputra614/arves-go/web"
)

func bindJSON(body string, v any) error {
	r := httptest.NewRequest("POST", "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return web.NewContext(nil, httptest.NewRecorder(), r).Bind(v)
}

func bindForm(body string, v any) error {
	r := httptest.NewRequest("POST", "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return web.NewContext(nil, httptest.NewRecorder(), r).Bind(v)
}

type account struct {
	database.Model
	database.SoftDeletes
	database.BelongsToTenant
	Name     string `form:"name"`
	Email    string `json:"email"`
	IsAdmin  bool   // no tag: never from a request
	Role     string `db:"role"`
	Password string `json:"-"`
	Balance  int64  `json:",omitempty"` // no name either
	Closed   string `form:"-" json:"closed"`
}

// The same fields are open to a form and to JSON, whatever the client sends.
func TestJSONFillsOnlyListedFields(t *testing.T) {
	body := map[string]any{
		"name": "Budi", "email": "b@x.test",
		"IsAdmin": true, "isadmin": true, "Role": "owner", "role": "owner", "Password": "x", "Balance": 9, "closed": "x",
		"id": 7, "ID": 7, "created_at": "2020-01-01T00:00:00Z", "updated_at": "2020-01-01T00:00:00Z",
		"deleted_at": "2020-01-01T00:00:00Z", "tenant_id": 2, "TenantID": 2,
		"Model": map[string]any{"id": 7}, "BelongsToTenant": map[string]any{"tenant_id": 2},
	}
	b, _ := json.Marshal(body)
	want := account{Name: "Budi", Email: "b@x.test"}
	var got account
	if err := bindJSON(string(b), &got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("JSON filled closed fields: %+v", got)
	}
	form := url.Values{}
	for k, v := range body {
		if s, ok := v.(string); ok {
			form.Set(k, s)
		} else {
			form.Set(k, "1")
		}
	}
	got = account{}
	if err := bindForm(form.Encode(), &got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("the form filled closed fields: %+v", got)
	}
}

// Values the handler set before Bind survive, for the closed fields too.
func TestJSONKeepsWhatTheHandlerSet(t *testing.T) {
	a := account{Role: "member", IsAdmin: true}
	a.ID, a.TenantID = 5, 3
	if err := bindJSON(`{"id":7,"tenant_id":2,"Role":"owner","IsAdmin":false,"name":"Baru"}`, &a); err != nil {
		t.Fatal(err)
	}
	if a.ID != 5 || a.TenantID != 3 || a.Role != "member" || !a.IsAdmin || a.Name != "Baru" {
		t.Errorf("%+v", a)
	}
}

// A model that writes its own columns instead of embedding database.Model.
func TestManagedColumnsAreNeverBound(t *testing.T) {
	type invoice struct {
		ID        int64     `db:"id" json:"id"`
		TenantID  int64     `db:"tenant_id" json:"tenant_id"`
		CreatedAt time.Time `db:"created_at" json:"created_at"`
		Total     int64     `db:"total" json:"total"`
	}
	var a, b invoice
	if err := bindJSON(`{"id":7,"tenant_id":2,"created_at":"2020-01-01T00:00:00Z","total":5}`, &a); err != nil {
		t.Fatal(err)
	}
	if err := bindForm("id=7&tenant_id=2&created_at=2020-01-01&total=5", &b); err != nil {
		t.Fatal(err)
	}
	if want := (invoice{Total: 5}); a != want || b != want {
		t.Errorf("json %+v, form %+v", a, b)
	}
	// An input struct (no db tag) may ask for an id: the author listed it.
	var in struct {
		ID int64 `json:"id"`
	}
	if err := bindJSON(`{"id":7}`, &in); err != nil || in.ID != 7 {
		t.Errorf("%+v %v", in, err)
	}
}

type line struct {
	SKU  string `json:"sku"`
	Cost int64  // no tag
}

// Closed fields stay closed at every depth.
func TestNestedJSONIsFilteredToo(t *testing.T) {
	type Paging struct {
		Page int `json:"page"`
		Max  int // no tag
	}
	type order struct {
		Paging
		Lines  []line          `json:"lines"`
		First  *line           `json:"first"`
		ByName map[string]line `json:"by_name"`
		ByID   map[int]*line   `json:"by_id"`
		Pair   [2]line         `json:"pair"`
		Owner  account         `json:"owner"`
		Any    any             `json:"any"`
	}
	l := `{"sku":"A","Cost":1}`
	var o order
	err := bindJSON(`{"page":2,"Max":9,"Paging":{"Max":9},"lines":[`+l+`,`+l+`],"first":`+l+`,"by_name":{"x":`+l+`},"by_id":{"4":`+l+`},"pair":[`+l+`],`+
		`"owner":{"id":1,"IsAdmin":true,"name":"Budi"},"any":{"a":[1,"x"]}}`, &o)
	if err != nil {
		t.Fatal(err)
	}
	a := line{SKU: "A"}
	want := order{Paging: Paging{Page: 2}, Lines: []line{a, a}, First: &a, ByName: map[string]line{"x": a}, ByID: map[int]*line{4: &a},
		Pair: [2]line{a, {}}, Owner: account{Name: "Budi"}, Any: map[string]any{"a": []any{1.0, "x"}}}
	if !reflect.DeepEqual(o, want) {
		t.Errorf("got  %+v\nwant %+v", o, want)
	}

	var rows []line
	if err := bindJSON(`[`+l+`,{"sku":"B"}]`, &rows); err != nil || !reflect.DeepEqual(rows, []line{a, {SKU: "B"}}) {
		t.Errorf("%+v %v", rows, err)
	}
	var viaAny any = &line{}
	if err := bindJSON(l, &viaAny); err != nil || *(viaAny.(*line)) != a {
		t.Errorf("%+v %v", viaAny, err)
	}
}

type upper string

func (u *upper) UnmarshalText(b []byte) error { *u = upper(strings.ToUpper(string(b))); return nil }

// What encoding/json did for listed fields still works.
func TestJSONValuesReadAsBefore(t *testing.T) {
	type input struct {
		Name    string             `form:"full_name"`
		Price   int64              `json:"price,string"`
		Note    *string            `json:"note"`
		At      time.Time          `json:"at"`
		Raw     json.RawMessage    `json:"raw"`
		Photo   []byte             `json:"photo"`
		Tags    []string           `json:"tags"`
		Rates   map[string]float64 `json:"rates"`
		Code    upper              `json:"code"`
		Ptr     **line             `json:"ptr"`
		Lines   []line             `json:"lines"`
		Default string             `json:"default"`
	}
	in := input{Default: "tetap", Lines: []line{{SKU: "lama"}}}
	err := bindJSON(`{"FULL_NAME":"Budi","price":"125000","note":"hai","at":"2026-12-23T10:00:00Z","raw":{"b":1, "a":"<x>"},
		"photo":"aGk=","tags":["a","b"],"rates":{"x":1.5},"code":"ab","ptr":{"sku":"P"},"lines":null,"unknown":{"deep":[1,2,{"x":null}]}} `, &in)
	if err != nil {
		t.Fatal(err)
	}
	if in.Name != "Budi" || in.Price != 125000 || *in.Note != "hai" || in.At.Hour() != 10 || string(in.Raw) != `{"b":1, "a":"<x>"}` ||
		string(in.Photo) != "hi" || len(in.Tags) != 2 || in.Rates["x"] != 1.5 || in.Code != "AB" || (**in.Ptr).SKU != "P" || in.Lines != nil || in.Default != "tetap" {
		t.Errorf("%+v", in)
	}
	var m map[string]any
	if err := bindJSON(`{"a":1}`, &m); err != nil || m["a"] != 1.0 {
		t.Errorf("%v %v", m, err)
	}
	if err := bindJSON(`null`, &in); err != nil || in.Name != "Budi" {
		t.Errorf("null must change nothing: %v", err)
	}
}

func TestBadJSONIs400(t *testing.T) {
	type node struct {
		Name string `json:"name"`
		Kids []node `json:"kids"`
	}
	deep := strings.Repeat(`{"kids":[`, 200_000)
	for name, body := range map[string]string{
		"empty": ``, "cut": `{"name":"x"`, "cut list": `{"kids":[{"name":"x"}`, "wrong end": `{"name":"x"]`, "no comma": `{"name":"x" "kids":[]}`,
		"last comma": `{"name":"x",}`, "wrong type": `{"name":5}`, "text for list": `{"kids":"x"}`, "list for object": `[]`, "object for list": `{"kids":{}}`,
		"text": `name=x`, "number": `5`, "too deep": deep,
	} {
		var n node
		err := bindJSON(body, &n)
		var h *web.HTTPError
		if !errors.As(err, &h) || h.Status != http.StatusBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Content-Type", "application/json")
	for _, body := range []string{`{"name":"` + strings.Repeat("x", 100), `{"kids":[{},{},{},{},{},{},{},{},{},{}`} {
		w := httptest.NewRecorder()
		r.Body = http.MaxBytesReader(w, readCloser{strings.NewReader(body)}, 20)
		var n node
		if e, ok := errs.As(web.NewContext(nil, w, r).Bind(&n)); !ok || e.Code != "ARV-HTTP-413" {
			t.Errorf("a body over the limit must be 413: %v", e)
		}
	}
}

type readCloser struct{ *strings.Reader }

func (readCloser) Close() error { return nil }

type tree map[string]tree

func TestTypeMadeOfItself(t *testing.T) {
	var v tree
	if err := bindJSON(`{"a":{"b":{},"c":null}}`, &v); err != nil || len(v["a"]) != 2 {
		t.Errorf("%v %v", v, err)
	}
	if err := bindJSON(strings.Repeat(`{"a":`, 200_000), &v); err == nil {
		t.Error("endless nesting accepted")
	}
}

// For a struct whose fields all have a json tag, Bind must agree with
// encoding/json on every input: the same values, or an error from both.
func FuzzJSONAgreesWithEncodingJSON(f *testing.F) {
	type sub struct {
		A string         `json:"a"`
		N *int8          `json:"n"`
		S []*sub         `json:"s"`
		M map[string]sub `json:"m"`
	}
	type in struct {
		Sub  sub            `json:"sub"`
		List []sub          `json:"list"`
		Pair [2]sub         `json:"pair"`
		Q    int            `json:"q,string"`
		F    float64        `json:"f"`
		B    bool           `json:"b"`
		Any  any            `json:"any"`
		Keys map[int]*sub   `json:"keys"`
		Free map[string]any `json:"free"`
	}
	for _, s := range []string{
		`{"sub":{"a":"x","n":1,"s":[{"a":"y"},null],"m":{"k":{"n":-1}}},"list":[{},{"A":"z"}],"pair":[{"a":"1"},{"a":"2"},{"a":"3"}]}`,
		`{"q":"12","f":1e3,"b":true,"any":[1,{"a":null}],"keys":{"1":{"a":"x"},"2":null},"free":{"x":[]}}`,
		`{"q":12}`, `{"q":null,"sub":null,"list":null,"keys":{"x":{}}}`, `{"sub":[1]}`, `{"list":{}}`, `[]`, `null`, `{"a":1,}`, `{"sub":{"n":300}}`,
		`{"list":[{"a":"1"}],"list":[{"n":2}]}`, `{"sub" {}}`, `{"list":[{} {}]}`, "{\"sub\":{\"a\":\"\\ud800\"}} x",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, body string) {
		if repeatsKey(json.NewDecoder(strings.NewReader(body))) {
			return // encoding/json mixes old list items into the new ones; Bind starts fresh
		}
		var want, got in
		wantErr := json.NewDecoder(strings.NewReader(body)).Decode(&want)
		gotErr := bindJSON(body, &got)
		if (wantErr == nil) != (gotErr == nil) {
			t.Fatalf("%q: encoding/json %v, Bind %v", body, wantErr, gotErr)
		}
		if wantErr == nil && !reflect.DeepEqual(want, got) {
			t.Fatalf("%q:\nencoding/json %+v\nBind          %+v", body, want, got)
		}
	})
}

// repeatsKey reports an object with the same key twice, ignoring case.
func repeatsKey(dec *json.Decoder) bool {
	tok, err := dec.Token()
	if err != nil {
		return false
	}
	seen := map[string]bool{}
	for d, ok := tok.(json.Delim); ok && dec.More(); {
		if d == '{' {
			key, err := dec.Token()
			if err != nil {
				return false
			}
			name := strings.ToLower(strings.ToUpper(key.(string)))
			if seen[name] {
				return true
			}
			seen[name] = true
		}
		before := dec.InputOffset()
		if repeatsKey(dec) {
			return true
		}
		if dec.InputOffset() == before {
			return false // broken JSON
		}
	}
	if _, ok := tok.(json.Delim); ok {
		dec.Token()
	}
	return false
}
