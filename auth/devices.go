package auth

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/web"
)

// Device is one place where a user is logged in. Track writes these.
type Device struct {
	database.Model
	UserID    int64     `db:"user_id" json:"-"`
	Key       string    `db:"session_key" json:"-"`
	UserAgent string    `db:"user_agent" json:"user_agent"`
	IP        string    `db:"ip" json:"ip"`
	LastSeen  time.Time `db:"last_seen_at" json:"last_seen_at"`
	Current   bool      `db:"-" json:"current"`
}

// TableName is "user_sessions".
func (Device) TableName() string { return "user_sessions" }

// RegisterMigrations adds the user_sessions table used by Track and Devices.
// It is safe to call more than once.
func RegisterMigrations() { registerOnce.Do(registerMigrations) }

var registerOnce sync.Once

func registerMigrations() {
	migrate.Register("0000_00_00_000050_create_user_sessions_table",
		func(s *migrate.Schema) error {
			return s.Create("user_sessions", func(t *migrate.Table) {
				t.ID()
				t.BigInteger("user_id").Index()
				t.String("session_key", 64).Unique()
				t.String("user_agent", 255)
				t.String("ip", 45)
				t.DateTime("last_seen_at")
				t.Timestamps()
			})
		},
		func(s *migrate.Schema) error { return s.Drop("user_sessions") })
}

const deviceKey = "auth_device"

// Track records each logged-in browser in user_sessions, so users can see
// their devices and log the others out. A session whose row was removed is
// logged out on its next request. Put it after Sessions, before handlers.
func Track(db *database.DB) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := web.NewContext(nil, w, r)
			uid := ID(c)
			if uid == 0 {
				next.ServeHTTP(w, r)
				return
			}
			s := c.Session()
			ctx := r.Context()
			key := s.GetString(deviceKey)
			devices := database.For[Device](db)
			if key == "" {
				d := Device{UserID: uid, Key: secure.RandomToken(24), UserAgent: clip(r.UserAgent(), 255), IP: clientIP(r), LastSeen: time.Now().UTC()}
				if err := devices.Create(ctx, &d); err == nil {
					s.Put(deviceKey, d.Key)
				}
				next.ServeHTTP(w, r)
				return
			}
			d, err := devices.Where("session_key", key).Where("user_id", uid).First(ctx)
			if database.IsNotFound(err) {
				Logout(c) // logged out from another device
				http.Redirect(w, r, r.URL.RequestURI(), http.StatusSeeOther)
				return
			}
			if err == nil && time.Since(d.LastSeen) > 5*time.Minute {
				devices.Where("id", d.ID).Update(ctx, map[string]any{"last_seen_at": time.Now().UTC(), "ip": clientIP(r)})
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Devices lists where the user is logged in, newest first. The current
// browser has Current set.
func Devices(c *web.Context, db *database.DB) ([]Device, error) {
	list, err := database.For[Device](db).Where("user_id", ID(c)).OrderBy("last_seen_at", "desc").Get(c.Context())
	cur := c.Session().GetString(deviceKey)
	for i := range list {
		list[i].Current = list[i].Key == cur
	}
	return list, err
}

// LogoutOthers logs the user out everywhere except this browser, for example
// after a password change.
func LogoutOthers(c *web.Context, db *database.DB) (int64, error) {
	return database.For[Device](db).Where("user_id", ID(c)).Where("session_key", "!=", c.Session().GetString(deviceKey)).ForceDelete(c.Context())
}

// LogoutDevice logs out one device of the logged-in user by its ID.
func LogoutDevice(c *web.Context, db *database.DB, id int64) error {
	_, err := database.For[Device](db).Where("user_id", ID(c)).Where("id", id).ForceDelete(c.Context())
	return err
}

// LogoutEverywhere removes every device of a user, for example when an admin
// locks the account. Their sessions end on the next request.
func LogoutEverywhere(ctx context.Context, db *database.DB, userID int64) error {
	_, err := database.For[Device](db).Where("user_id", userID).ForceDelete(ctx)
	return err
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return clip(r.RemoteAddr, 45)
	}
	return host
}
