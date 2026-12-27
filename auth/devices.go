package auth

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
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

// TrackOptions changes Track.
type TrackOptions struct {
	// MaxSessions keeps at most this many devices per user; logging in on
	// one more logs out the device seen longest ago. 0 means no limit.
	MaxSessions int
	// IdleTimeout logs a device out when it has not been seen for this
	// long, on the server, whatever its cookie says. 0 means only the
	// session cookie's own lifetime counts. Activity is written at most
	// every 5 minutes, so keep it above that.
	IdleTimeout time.Duration
}

// tracking lets Login, Logout and RotateSession reach the device table of
// the request they run in.
type tracking struct {
	db   *database.DB
	opt  TrackOptions
	seen *Device // the device of this request, once it was looked up
}

type trackingKey struct{}

// TrackDefault is the tracking every app with a database gets from
// foundation, so a cookie copied before logout is worthless after it. A
// session that was logged out elsewhere becomes a guest's. db is asked per
// request, because an app may set its database after its routes.
//
// Until the user_sessions table exists (see RegisterMigrations) sessions work
// without tracking, and log says so once; with TrackPolicy{Required: true}
// (foundation in production) logged-in requests get 503 instead. A database
// that cannot be asked always gives 503 to logged-in requests.
//
//go:noinline
func TrackDefault(db func() *database.DB, log *slog.Logger, policy ...TrackPolicy) func(http.Handler) http.Handler {
	ready := &tableCheck{log: log}
	required := len(policy) > 0 && policy[0].Required
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			d := db()
			if d == nil {
				next.ServeHTTP(w, r)
				return
			}
			if ok, err := ready.ok(r.Context(), d); !ok {
				if (err != nil || required) && sessionUser(r) != 0 {
					unchecked(w, r, log, err)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			tr := &tracking{db: d}
			r = r.WithContext(context.WithValue(r.Context(), trackingKey{}, tr))
			c := web.NewContext(nil, w, r)
			if uid := sessionUser(r); uid != 0 {
				gone, err := tr.check(c, uid)
				if err != nil {
					// Do not guess: the session may have been logged out.
					unchecked(w, r, log, err)
					return
				}
				if gone {
					c.Session().Regenerate()
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// TrackPolicy changes TrackDefault.
type TrackPolicy struct {
	// Required refuses logged-in requests while there is no user_sessions
	// table, because logout could not end a copied cookie.
	Required bool
}

// unchecked answers a logged-in request whose session cannot be checked.
func unchecked(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	log.ErrorContext(r.Context(), "auth: the session could not be checked", "err", err)
	w.Header().Set("Retry-After", "5")
	http.Error(w, "503 service unavailable: please try again shortly", http.StatusServiceUnavailable)
}

// tableCheck remembers whether a database has the user_sessions table. While
// it is missing it looks again once a minute, so running `arves migrate`
// needs no restart.
type tableCheck struct {
	log    *slog.Logger
	found  atomic.Pointer[database.DB]
	mu     sync.Mutex
	again  time.Time
	warned bool
}

// ok reports whether db has a usable user_sessions table. An error means it
// could not be found out, which is not the same as a missing table.
func (t *tableCheck) ok(ctx context.Context, db *database.DB) (bool, error) {
	if t.found.Load() == db {
		return true, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if time.Now().Before(t.again) {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := database.For[Device](db.Primary()).Limit(1).Get(ctx)
	if err == nil {
		t.found.Store(db)
		return true, nil
	}
	has, herr := (&migrate.Schema{DB: db.Primary(), Ctx: ctx}).HasTable("user_sessions")
	if herr != nil || has {
		return false, err // the database fails: ask again on the next request
	}
	t.again = time.Now().Add(time.Minute)
	if !t.warned {
		t.warned = true
		t.log.WarnContext(ctx, "auth: no user_sessions table, so logout cannot end copies of a session cookie; run: arves migrate", "err", err)
	}
	return false, nil
}

// Track records each logged-in browser in user_sessions, so users can see
// their devices and log the others out. Put it after Sessions, before
// handlers. A session whose row was removed is logged out on its next
// request, even when someone kept a copy of its cookie: the cookie alone
// is no longer enough.
//
// With Track, Login records the device at once, Logout removes it (so a
// copied cookie cannot be replayed after logout), and RotateSession gives it
// a new key.
//
// foundation already tracks every page of an app with a database (see
// TrackDefault). Add Track or TrackWith to a group for its options, for
// another database, or for the redirect it answers a logged-out session with.
func Track(db *database.DB) func(http.Handler) http.Handler {
	return TrackWith(db, TrackOptions{})
}

// TrackWith is Track with a limit on devices per user and an idle timeout.
func TrackWith(db *database.DB, opt TrackOptions) func(http.Handler) http.Handler {
	if opt.IdleTimeout > 0 {
		idleLimits.Lock()
		if old := idleLimits.of[db]; old == 0 || opt.IdleTimeout < old {
			idleLimits.of[db] = opt.IdleTimeout
		}
		idleLimits.Unlock()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tr := &tracking{db: db, opt: opt}
			if outer, _ := r.Context().Value(trackingKey{}).(*tracking); outer != nil && outer.db == db {
				tr.seen = outer.seen
			}
			r = r.WithContext(context.WithValue(r.Context(), trackingKey{}, tr))
			c := web.NewContext(nil, w, r)
			uid := sessionUser(r)
			if uid == 0 || isTokenLogin(c) {
				next.ServeHTTP(w, r)
				return
			}
			gone, err := tr.check(c, uid)
			if err != nil {
				// Do not guess: the session may have been logged out.
				unchecked(w, r, slog.Default(), err)
				return
			}
			if gone { // logged out from another device, or idle too long
				c.Session().Regenerate()
				to := r.URL.RequestURI()
				if !web.IsLocalPath(to) {
					to = "/" // "//evil.com/x" would leave the site
				}
				http.Redirect(w, r, to, http.StatusSeeOther)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// check looks up the device of a logged-in session and reports whether it was
// logged out. A session from before tracking gets a device now.
func (tr *tracking) check(c *web.Context, uid int64) (gone bool, err error) {
	key := c.Session().GetString(deviceKey)
	if key == "" {
		tr.add(c, uid)
		return false, nil
	}
	// A client that hangs up must not cut the check short.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Context()), 5*time.Second)
	defer cancel()
	devices := database.For[Device](tr.db.Primary()) // a login of a moment ago must be there
	if tr.seen == nil || tr.seen.Key != key {
		d, err := devices.Where("session_key", key).Where("user_id", uid).First(ctx)
		if database.IsNotFound(err) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		tr.seen = &d
	}
	d := tr.seen
	if tr.opt.IdleTimeout > 0 && time.Since(d.LastSeen) > tr.opt.IdleTimeout {
		devices.Where("id", d.ID).ForceDelete(ctx)
		return true, nil
	}
	// Past the shortest IdleTimeout of the app the row stays as it is, so that
	// a page outside that group does not bring an idle device back to life.
	if idle := time.Since(d.LastSeen); idle > 5*time.Minute && (tr.opt.IdleTimeout > 0 || !pastIdleLimit(tr.db, idle)) {
		devices.Where("id", d.ID).Update(ctx, map[string]any{"last_seen_at": time.Now().UTC(), "ip": clientIP(c.Request)})
	}
	return false, nil
}

// idleLimits holds the shortest IdleTimeout per database, from TrackWith.
var idleLimits = struct {
	sync.RWMutex
	of map[*database.DB]time.Duration
}{of: map[*database.DB]time.Duration{}}

func pastIdleLimit(db *database.DB, idle time.Duration) bool {
	idleLimits.RLock()
	defer idleLimits.RUnlock()
	limit := idleLimits.of[db]
	return limit > 0 && idle > limit
}

func isTokenLogin(c *web.Context) bool {
	_, ok := ViaToken(c)
	return ok
}

func trackingOf(c *web.Context) *tracking {
	tr, _ := c.Request.Context().Value(trackingKey{}).(*tracking)
	return tr
}

// add records a new device for the session and keeps the user within
// MaxSessions.
func (tr *tracking) add(c *web.Context, uid int64) {
	r := c.Request
	ctx := r.Context()
	d := Device{UserID: uid, Key: secure.RandomToken(24), UserAgent: clip(r.UserAgent(), 255), IP: clientIP(r), LastSeen: time.Now().UTC()}
	if err := database.For[Device](tr.db).Create(ctx, &d); err != nil {
		return
	}
	c.Session().Put(deviceKey, d.Key)
	tr.seen = &d
	if tr.opt.MaxSessions > 0 {
		list, err := database.For[Device](tr.db).Where("user_id", uid).OrderBy("last_seen_at", "desc").OrderBy("id", "desc").Get(ctx)
		if err != nil || len(list) <= tr.opt.MaxSessions {
			return
		}
		var old []any
		for _, x := range list[tr.opt.MaxSessions:] {
			if x.ID != d.ID {
				old = append(old, x.ID)
			}
		}
		if len(old) > 0 {
			database.For[Device](tr.db).WhereIn("id", old...).ForceDelete(ctx)
		}
	}
}

// forget removes the device of the current session, if any.
func (tr *tracking) forget(c *web.Context) {
	if key := c.Session().GetString(deviceKey); key != "" {
		database.For[Device](tr.db).Where("session_key", key).ForceDelete(c.Context())
	}
}

// Tracked reports whether the request passed Track, so devices are recorded.
func Tracked(c *web.Context) bool { return trackingOf(c) != nil }

// RotateSession gives the session a new CSRF token and, with Track, a new
// device key, keeping the login and other values. Call it after a privilege
// change (a role granted, a password confirmed, 2FA turned on): copies of
// the cookie taken before stop working. Without Track only the CSRF token
// changes, because a cookie session cannot be revoked on the server alone.
func RotateSession(c *web.Context) {
	s := c.Session()
	s.RenewToken()
	tr := trackingOf(c)
	if tr == nil {
		return
	}
	old := s.GetString(deviceKey)
	if old == "" {
		return
	}
	key := secure.RandomToken(24)
	n, err := database.For[Device](tr.db).Where("session_key", old).Update(c.Context(), map[string]any{"session_key": key})
	if err == nil && n == 1 {
		s.Put(deviceKey, key)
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

// PruneDevices removes devices not seen for olderThan, so user_sessions
// does not keep rows of browsers that never came back. Schedule it daily.
func PruneDevices(ctx context.Context, db *database.DB, olderThan time.Duration) (int64, error) {
	return database.For[Device](db).Where("last_seen_at", "<", time.Now().UTC().Add(-olderThan)).ForceDelete(ctx)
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
