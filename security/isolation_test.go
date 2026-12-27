package security_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/storage"
)

func TestPublicDiskKeepsTenantFilesPrivate(t *testing.T) {
	disk := storage.Local{Root: t.TempDir()}
	for _, name := range []string{"tenants/acme/invoice.pdf", "photo.png"} {
		if err := disk.Put(name, strings.NewReader("data")); err != nil {
			t.Fatal(err)
		}
	}
	get := func(d storage.Local, path string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.Path = path
		d.Public().ServeHTTP(w, r)
		return w.Code
	}
	for _, p := range []string{"/tenants/acme/invoice.pdf", "/Tenants/acme/invoice.pdf", "//tenants/acme/invoice.pdf", "/./tenants/acme/invoice.pdf", "/x/../tenants/acme/invoice.pdf"} {
		if got := get(disk, p); got == 200 {
			t.Errorf("%s is public", p)
		}
	}
	if get(disk, "/photo.png") != 200 {
		t.Error("ordinary files stay public")
	}
	disk.PublicTenants = true
	if get(disk, "/tenants/acme/invoice.pdf") != 200 {
		t.Error("PublicTenants must serve them")
	}
}

func production(t *testing.T, env map[string]string) (*foundation.App, error) {
	t.Helper()
	for k, v := range env {
		t.Setenv(k, v)
	}
	cfg := config.App{Name: "T", Env: "production", Key: key, Lang: "en", Timezone: "UTC", Port: 8080}
	return foundation.New(cfg, foundation.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
}

func get(h http.Handler, path string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	r.RemoteAddr = "127.0.0.1:5000"
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestProductionRefusesTrustingEveryProxy(t *testing.T) {
	for _, bad := range []string{"0.0.0.0/0", "::/0", "127.0.0.1/8,0.0.0.0/1"} {
		if _, err := production(t, map[string]string{"TRUSTED_PROXIES": bad}); err == nil {
			t.Errorf("TRUSTED_PROXIES=%s must stop the app", bad)
		}
	}
	if _, err := production(t, map[string]string{"TRUSTED_PROXIES": "10.0.0.0/8,127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
}

func TestMetricsAndHSTSInProduction(t *testing.T) {
	a, err := production(t, map[string]string{"METRICS_ENABLED": "true", "METRICS_TOKEN": ""})
	if err != nil {
		t.Fatal(err)
	}
	if w := get(a.Handler(), "/metrics"); w.Code != 404 {
		t.Errorf("production without METRICS_TOKEN: %d", w.Code)
	}
	if h := get(a.Handler(), "/healthz").Header().Get("Strict-Transport-Security"); !strings.Contains(h, "includeSubDomains") {
		t.Errorf("default HSTS: %q", h)
	}
	a, err = production(t, map[string]string{"METRICS_TOKEN": "s3cret", "HSTS": "host"})
	if err != nil {
		t.Fatal(err)
	}
	if w := get(a.Handler(), "/metrics", "Authorization", "Bearer s3cret"); w.Code != 200 {
		t.Errorf("with the token: %d", w.Code)
	}
	if h := get(a.Handler(), "/healthz").Header().Get("Strict-Transport-Security"); h != "max-age=63072000" {
		t.Errorf("HSTS=host: %q", h)
	}
	a, _ = production(t, map[string]string{"HSTS": "off"})
	if h := get(a.Handler(), "/healthz").Header().Get("Strict-Transport-Security"); h != "" {
		t.Errorf("HSTS=off: %q", h)
	}
}
