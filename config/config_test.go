package config

import "testing"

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
	a, err := Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	if a.Env != "local" || a.Port != 8080 || !a.Debug || a.API {
		t.Errorf("defaults = %+v", a)
	}
}
