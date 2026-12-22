package auth

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/web"
)

// Two-factor login, ready to use. The state lives in its own table
// (user_two_factors), so the users table stays as it is.
//
// Login, after the password was right:
//
//	on, err := auth.TwoFactorOn(ctx, db, u.ID)
//	if on {
//	    auth.BeginTwoFactor(c, u.ID, remember)
//	    return c.Redirect("/login/code")
//	}
//	auth.Login(c, u.ID)
//
// On the code page:
//
//	id, ok := auth.PendingTwoFactor(c) // !ok: back to the login page
//	ok, err := auth.CheckTwoFactor(ctx, db, id, code)
//	if ok { auth.FinishTwoFactor(c) }
//
// Turning it on: SetupTwoFactor shows a secret, EnableTwoFactor checks the
// first code and returns the recovery codes.

const (
	twoFactorTries = 5                // wrong codes in a row before a pause
	twoFactorPause = 15 * time.Minute // how long the pause lasts
	twoFactorWait  = 10 * time.Minute // time to type the code after the password
)

// ErrTwoFactorPaused means too many wrong codes were typed for this user.
// Every code is refused until the pause ends, on every device.
var ErrTwoFactorPaused = errors.New("auth: too many wrong codes, try again in 15 minutes")

type twoFactor struct {
	database.Model
	UserID    int64            `db:"user_id"`
	Secret    secure.Encrypted `db:"secret"`
	Recovery  string           `db:"recovery"` // JSON list of hashes
	LastStep  int64            `db:"last_step"`
	Failures  int64            `db:"failures"`
	PausedTo  *time.Time       `db:"paused_until"`
	EnabledAt *time.Time       `db:"enabled_at"`
}

func (twoFactor) TableName() string { return "user_two_factors" }

// RegisterTwoFactorMigrations adds the user_two_factors table. It is safe to
// call more than once.
func RegisterTwoFactorMigrations() { twoFactorOnce.Do(registerTwoFactor) }

var twoFactorOnce sync.Once

func registerTwoFactor() {
	migrate.Register("0000_00_00_000051_create_user_two_factors_table",
		func(s *migrate.Schema) error {
			return s.Create("user_two_factors", func(t *migrate.Table) {
				t.ID()
				t.BigInteger("user_id").Unique()
				t.Text("secret")
				t.Text("recovery")
				t.BigInteger("last_step").Default(0)
				t.BigInteger("failures").Default(0)
				t.DateTime("paused_until").Nullable()
				t.DateTime("enabled_at").Nullable()
				t.Timestamps()
			})
		},
		func(s *migrate.Schema) error { return s.Drop("user_two_factors") })
}

func findTwoFactor(ctx context.Context, db *database.DB, userID int64) (twoFactor, bool, error) {
	t, err := database.For[twoFactor](db).Where("user_id", userID).First(ctx)
	if database.IsNotFound(err) {
		return t, false, nil
	}
	return t, err == nil, err
}

// TwoFactorOn reports whether the user must type a code after the password.
// Do not log anyone in when it returns an error.
func TwoFactorOn(ctx context.Context, db *database.DB, userID int64) (bool, error) {
	t, found, err := findTwoFactor(ctx, db, userID)
	return found && t.EnabledAt != nil, err
}

// SetupTwoFactor returns the secret to show as a QR code (see TOTPURL) while
// the user turns two-factor on. It stays the same until EnableTwoFactor
// succeeds, so reloading the page does not break a scanned code. It returns
// "" when two-factor is already on: the secret is never shown again.
func SetupTwoFactor(ctx context.Context, db *database.DB, userID int64) (string, error) {
	t, found, err := findTwoFactor(ctx, db, userID)
	if err != nil {
		return "", err
	}
	if found {
		if t.EnabledAt != nil {
			return "", nil
		}
		return string(t.Secret), nil
	}
	t = twoFactor{UserID: userID, Secret: secure.Encrypted(NewTOTPSecret()), Recovery: "[]"}
	if err := database.For[twoFactor](db).Create(ctx, &t); err != nil {
		// two tabs at once: the other one made the row
		if again, ok, err2 := findTwoFactor(ctx, db, userID); err2 == nil && ok && again.EnabledAt == nil {
			return string(again.Secret), nil
		}
		return "", err
	}
	return string(t.Secret), nil
}

// EnableTwoFactor turns two-factor on when code matches the secret from
// SetupTwoFactor. It returns eight recovery codes: show them once and ask the
// user to keep them, because only their hashes are stored. Ask for the
// password first, and log other devices out after (LogoutOthers).
func EnableTwoFactor(ctx context.Context, db *database.DB, userID int64, code string) (recovery []string, ok bool, err error) {
	t, found, err := findTwoFactor(ctx, db, userID)
	if err != nil || !found || t.EnabledAt != nil {
		return nil, false, err
	}
	step, ok := VerifyTOTPStep(string(t.Secret), code, t.LastStep)
	if !ok {
		return nil, false, nil
	}
	plain, hashes := RecoveryCodes(8)
	b, err := json.Marshal(hashes)
	if err != nil {
		return nil, false, err
	}
	n, err := database.For[twoFactor](db).Where("id", t.ID).WhereNull("enabled_at").Update(ctx, map[string]any{
		"enabled_at": time.Now().UTC(), "last_step": step, "recovery": string(b), "failures": 0, "paused_until": nil})
	if err != nil || n == 0 {
		return nil, false, err
	}
	return plain, true, nil
}

// CheckTwoFactor checks a code from the authenticator app or a recovery code.
// Every code works once. After 5 wrong codes in a row it returns
// ErrTwoFactorPaused for 15 minutes, which stops guessing from many
// addresses at once.
func CheckTwoFactor(ctx context.Context, db *database.DB, userID int64, code string) (bool, error) {
	t, found, err := findTwoFactor(ctx, db, userID)
	if err != nil || !found || t.EnabledAt == nil {
		return false, err
	}
	now := time.Now().UTC()
	failures := t.Failures
	if t.PausedTo != nil {
		if now.Before(*t.PausedTo) {
			return false, ErrTwoFactorPaused
		}
		failures = 0
	}
	// Count the try before looking at the code. Of several requests at the
	// same time only one passes here, so they cannot share one try.
	try := map[string]any{"failures": failures + 1, "paused_until": nil}
	if failures+1 >= twoFactorTries {
		try["paused_until"] = now.Add(twoFactorPause)
	}
	q := database.For[twoFactor](db).Where("id", t.ID).Where("failures", t.Failures).Where("last_step", t.LastStep).Where("recovery", t.Recovery)
	if n, err := q.Update(ctx, try); err != nil || n == 0 {
		return false, err
	}
	good := map[string]any{"failures": 0, "paused_until": nil}
	if step, ok := VerifyTOTPStep(string(t.Secret), code, t.LastStep); ok {
		good["last_step"] = step
	} else {
		var hashes []string
		if err := json.Unmarshal([]byte(t.Recovery), &hashes); err != nil {
			return false, err
		}
		left, ok := UseRecoveryCode(hashes, code)
		if !ok {
			return false, nil
		}
		b, err := json.Marshal(left)
		if err != nil {
			return false, err
		}
		good["recovery"] = string(b)
	}
	n, err := database.For[twoFactor](db).Where("id", t.ID).Where("last_step", t.LastStep).Where("recovery", t.Recovery).Update(ctx, good)
	return err == nil && n == 1, err
}

// RecoveryLeft tells how many recovery codes are unused, to warn the user
// when they run out.
func RecoveryLeft(ctx context.Context, db *database.DB, userID int64) (int, error) {
	t, found, err := findTwoFactor(ctx, db, userID)
	if err != nil || !found {
		return 0, err
	}
	var hashes []string
	err = json.Unmarshal([]byte(t.Recovery), &hashes)
	return len(hashes), err
}

// DisableTwoFactor turns two-factor off and forgets the secret and recovery
// codes. Ask for the password first.
func DisableTwoFactor(ctx context.Context, db *database.DB, userID int64) error {
	_, err := database.For[twoFactor](db).Where("user_id", userID).ForceDelete(ctx)
	return err
}

// ---- the step between password and code ----

const (
	pendingUserKey     = "auth_2fa_user"
	pendingAtKey       = "auth_2fa_at"
	pendingRememberKey = "auth_2fa_remember"
)

// BeginTwoFactor remembers that the password was right. The user is not
// logged in yet: auth.ID stays 0 until FinishTwoFactor. remember is for a
// "keep me logged in" box, or 0.
func BeginTwoFactor(c *web.Context, userID int64, remember time.Duration) {
	Logout(c)
	s := c.Session()
	s.Put(pendingUserKey, float64(userID))
	s.Put(pendingAtKey, float64(time.Now().Unix()))
	s.Put(pendingRememberKey, float64(remember/time.Second))
}

// PendingTwoFactor returns the user who still has to type a code. It is
// false when nobody typed a right password in the last 10 minutes.
func PendingTwoFactor(c *web.Context) (int64, bool) {
	s := web.PeekSession(c.Request.Context())
	if s == nil {
		return 0, false
	}
	id, at := number(s.Get(pendingUserKey)), number(s.Get(pendingAtKey))
	if id == 0 || time.Since(time.Unix(at, 0)) > twoFactorWait {
		return 0, false
	}
	return id, true
}

// FinishTwoFactor logs the pending user in. Call it only after
// CheckTwoFactor said yes. It returns false when the wait was over.
func FinishTwoFactor(c *web.Context) bool {
	id, ok := PendingTwoFactor(c)
	if !ok {
		return false
	}
	remember := time.Duration(number(c.Session().Get(pendingRememberKey))) * time.Second
	Login(c, id) // also clears the pending values
	if remember > 0 {
		Remember(c, remember)
	}
	return true
}

func number(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	}
	return 0
}
