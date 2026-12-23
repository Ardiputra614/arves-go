package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	ok := App{Env: "local", Lang: "en", Timezone: "Asia/Jakarta", Port: 8080}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid config refused: %v", err)
	}
	if ok.Location().String() != "Asia/Jakarta" {
		t.Errorf("location = %s", ok.Location())
	}
	bad := []App{
		{Env: "staging", Lang: "en", Timezone: "UTC", Port: 8080},
		{Env: "local", Lang: "fr", Timezone: "UTC", Port: 8080},
		{Env: "local", Lang: "en", Timezone: "Mars/Base", Port: 8080},
		{Env: "local", Lang: "en", Timezone: "UTC", Port: 70000},
		{Env: "production", Lang: "en", Timezone: "UTC", Port: 8080},
	}
	for i, a := range bad {
		if a.Validate() == nil {
			t.Errorf("case %d should fail: %+v", i, a)
		}
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("APP_ENV", "")
	t.Setenv("APP_PORT", "")
	t.Setenv("PORT", "")
	a, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if a.Env != "local" || a.Port != 8080 || !a.Debug || a.API {
		t.Errorf("defaults = %+v", a)
	}
}

// A hosting panel such as ARVEDEPLOY gives each release its port in PORT and
// checks the app there, also when APP_PORT was copied from .env.example.
func TestPortFromHostingPanel(t *testing.T) {
	for _, c := range []struct {
		port, appPort string
		want          int
	}{
		{"31234", "", 31234},
		{"31234", "8080", 31234},
		{" 31234 ", "8080", 31234},
		{"", "9000", 9000},
		{"", "", 8080},
	} {
		t.Setenv("PORT", c.port)
		t.Setenv("APP_PORT", c.appPort)
		a, err := Load("does-not-exist.env")
		if err != nil || a.Port != c.want {
			t.Errorf("PORT=%q APP_PORT=%q: port %d, want %d (%v)", c.port, c.appPort, a.Port, c.want, err)
		}
	}

	// APP_PORT in a .env next to the binary does not win either.
	file := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(file, []byte("APP_PORT=8080\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PORT", "31234")
	if a, err := Load(file); err != nil || a.Port != 31234 {
		t.Errorf("with a .env: port %d (%v)", a.Port, err)
	}

	// A wrong value names the setting it came from.
	for _, bad := range []string{"abc", "70000", "-1"} {
		t.Setenv("PORT", bad)
		if _, err := Load("does-not-exist.env"); err == nil || !strings.Contains(err.Error(), "PORT=") || strings.Contains(err.Error(), "APP_PORT=\"") {
			t.Errorf("PORT=%s: %v", bad, err)
		}
	}
}
