// Package config reads the app settings from .env and the environment.
package config

import (
	"encoding/base64"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // time zones work on servers without tzdata

	"github.com/joho/godotenv"

	"github.com/Ardiputra614/arves-go/errs"
)

// App holds the settings every ARVES GO app has.
type App struct {
	Name     string // APP_NAME
	Env      string // APP_ENV: local, testing or production
	Key      string // APP_KEY, required in production
	URL      string // APP_URL
	Port     int    // PORT from the hosting panel, else APP_PORT, else 8080
	Lang     string // APP_LANG: en (default) or id
	Timezone string // APP_TIMEZONE, UTC by default
	Debug    bool   // APP_DEBUG, true by default outside production
	API      bool   // APP_API: true for a JSON-only backend

	location *time.Location
}

// Load reads .env (if it exists) and returns the app settings.
// Values already set in the environment win over .env.
func Load(files ...string) (App, error) {
	if len(files) == 0 {
		files = []string{".env"}
	}
	for _, f := range files {
		if _, err := os.Stat(f); err == nil {
			if err := godotenv.Load(f); err != nil {
				return App{}, err
			}
		}
	}
	cfg := App{
		Name:     Env("APP_NAME", "ARVES GO"),
		Env:      Env("APP_ENV", "local"),
		Key:      Env("APP_KEY", ""),
		URL:      Env("APP_URL", "http://localhost:8080"),
		Lang:     Env("APP_LANG", "en"),
		Timezone: Env("APP_TIMEZONE", "UTC"),
	}
	// Hosting panels give each release its own port in PORT and send visitors
	// and health checks there. APP_PORT often still holds the 8080 copied
	// from .env.example, so PORT wins.
	name := "APP_PORT"
	if Env("PORT", "") != "" {
		name = "PORT"
	}
	port, err := intEnv(name, 8080)
	if err != nil {
		return cfg, err
	}
	if port < 0 || port > 65535 {
		return cfg, errs.New("ARV-CFG-004", name, strconv.Itoa(port)).At(".env", 0)
	}
	cfg.Port = port
	cfg.Debug = Bool("APP_DEBUG", cfg.Env != "production")
	cfg.API = Bool("APP_API", false)
	return cfg, cfg.Validate()
}

// Validate checks the settings and returns the first problem found.
func (a *App) Validate() error {
	switch a.Env {
	case "local", "testing", "production":
	default:
		return errs.New("ARV-CFG-005", a.Env).At(".env", 0)
	}
	if a.Lang != "en" && a.Lang != "id" {
		return errs.New("ARV-CFG-003", a.Lang).At(".env", 0)
	}
	errs.SetLang(a.Lang)
	if a.Timezone == "" {
		a.Timezone = "UTC"
	}
	loc, err := time.LoadLocation(a.Timezone)
	if err != nil {
		return errs.New("ARV-CFG-002", a.Timezone).At(".env", 0).Wrap(err)
	}
	a.location = loc
	if a.Port == 0 {
		a.Port = 8080
	}
	if a.Port < 1 || a.Port > 65535 {
		return errs.New("ARV-CFG-004", "APP_PORT", strconv.Itoa(a.Port)).At(".env", 0)
	}
	if a.IsProduction() && a.Key == "" {
		return errs.New("ARV-CFG-001", "APP_KEY").At(".env", 0)
	}
	if a.IsProduction() && !strongKey(a.Key) {
		return errs.New("ARV-CFG-007").At(".env", 0)
	}
	if a.IsProduction() && a.Debug && !Bool("APP_DEBUG_IN_PRODUCTION", false) {
		return errs.New("ARV-CFG-008").At(".env", 0)
	}
	return nil
}

// strongKey refuses an APP_KEY that is short or made of a few repeated
// characters ("aaaa...", "abab..."), which anyone could guess. Keys from
// `arves key:generate` always pass.
func strongKey(key string) bool {
	k := strings.TrimSpace(key)
	if b, ok := strings.CutPrefix(k, "base64:"); ok {
		raw, err := base64.StdEncoding.DecodeString(b)
		if err != nil {
			return false
		}
		k = string(raw)
	}
	if len(k) < 32 {
		return false
	}
	seen := map[byte]bool{}
	for i := 0; i < len(k); i++ {
		seen[k[i]] = true
	}
	return len(seen) >= 8
}

// WeakKeys counts the keys in a comma separated list (APP_PREVIOUS_KEYS)
// that production would not accept as APP_KEY.
func WeakKeys(list string) int {
	n := 0
	for _, k := range strings.Split(list, ",") {
		if strings.TrimSpace(k) != "" && !strongKey(k) {
			n++
		}
	}
	return n
}

// IsProduction reports whether APP_ENV=production.
func (a App) IsProduction() bool { return a.Env == "production" }

// Location returns the app time zone. Times are stored in UTC and shown in this zone.
func (a App) Location() *time.Location {
	if a.location == nil {
		if loc, err := time.LoadLocation(a.Timezone); err == nil {
			return loc
		}
		return time.UTC
	}
	return a.location
}

// Env returns the environment variable key, or def when it is empty.
func Env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// Bool reads a true/false setting. 1, true, yes and on mean true.
func Bool(key string, def bool) bool {
	switch strings.ToLower(Env(key, "")) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

func intEnv(key string, def int) (int, error) {
	v := Env(key, "")
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, errs.New("ARV-CFG-004", key, v).At(".env", 0)
	}
	return n, nil
}
