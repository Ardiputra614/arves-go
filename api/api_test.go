package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arves-go/api"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/web"
)

type storeProduct struct {
	Name   string  `json:"name" validate:"required,max=120"`
	Price  int64   `json:"price" validate:"required,min=0"`
	Status string  `json:"status" validate:"in=aktif|draf"`
	Email  string  `json:"email" validate:"email"`
	Note   *string `json:"note"`
	Secret string  `json:"-"`
}

type productJSON struct {
	database.Model
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

func newRouter() *router.Router {
	return router.New(&web.Kernel{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func TestOpenAPI(t *testing.T) {
	r := newRouter()
	ok := func(c *web.Context) error { return nil }
	r.Get("/", ok).Name("home")
	r.Group("/api/v1", func(g *router.Router) {
		g.Get("/products", ok).Name("api.products").Returns(200, api.Page[productJSON]{})
		g.Post("/products", ok).Name("api.products.store").Describe("Create a product").
			Accepts(storeProduct{}).Returns(201, productJSON{})
		g.Delete("/products/{id}", ok).Name("api.products.destroy")
	})
	b, err := api.OpenAPI(r, api.Info{Title: "Toko API", Bearer: true})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	paths := doc["paths"].(map[string]any)
	if _, ok := paths["/"]; ok {
		t.Fatal("web route in the API document")
	}
	post := paths["/api/v1/products"].(map[string]any)["post"].(map[string]any)
	body := post["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	props := body["properties"].(map[string]any)
	if _, leaked := props["Secret"]; leaked {
		t.Fatal(`json:"-" field in the schema`)
	}
	js := string(b)
	for _, want := range []string{`"summary": "Create a product"`, `"maxLength": 120`, `"minimum": 0`, `"format": "email"`,
		`"aktif"`, `"required": [`, `"name": "id"`, `"in": "path"`, `"201"`, `"422"`, `"bearer"`, `"format": "date-time"`,
		`"null"`, `"operationId": "api.products.destroy"`} {
		if !strings.Contains(js, want) {
			t.Errorf("missing %s", want)
		}
	}
	model := post["responses"].(map[string]any)["201"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["properties"].(map[string]any)
	if _, ok := model["id"]; !ok {
		t.Errorf("embedded model fields missing: %v", model)
	}
}

func TestDeprecated(t *testing.T) {
	since := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	sunset := time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC)
	h := api.Deprecated(since, sunset, "/api/v2")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/x", nil))
	if w.Header().Get("Deprecation") != "@1798761600" || w.Header().Get("Sunset") != "Wed, 30 Jun 2027 00:00:00 GMT" ||
		w.Header().Get("Link") != `</api/v2>; rel="successor-version"` {
		t.Fatalf("headers: %v", w.Header())
	}
}

func TestMapAndPage(t *testing.T) {
	type row struct{ N int }
	p := api.NewPage([]row{{1}, {2}}, 9, func(r row) int { return r.N * 10 })
	b, _ := json.Marshal(p)
	if string(b) != `{"data":[10,20],"next":9}` {
		t.Fatalf("page: %s", b)
	}
}
