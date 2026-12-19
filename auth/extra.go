package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/web"
)

// Remember keeps the user logged in for d ("remember me"), also after the
// browser closes. Call it right after Login.
func Remember(c *web.Context, d time.Duration) { c.Session().RememberFor(d) }

// ---- password reset ----

// ResetURL returns a signed "choose a new password" link, valid for ttl.
// It also stops working once the password changes, so it works only once.
// passwordHash is the user's current stored hash.
func ResetURL(keys *secure.Keyring, baseURL string, userID int64, passwordHash string, ttl time.Duration) string {
	path := "/password/reset/" + strconv.FormatInt(userID, 10) + "/" + shortHash(passwordHash)
	return strings.TrimSuffix(baseURL, "/") + keys.SignURL(path, ttl)
}

// CheckResetLink reports whether the request is an untouched, unexpired reset
// link for this user and their current password.
func CheckResetLink(keys *secure.Keyring, r *http.Request, userID int64, passwordHash string) bool {
	want := "/password/reset/" + strconv.FormatInt(userID, 10) + "/" + shortHash(passwordHash)
	return r.URL.Path == want && keys.CheckURL(r.URL)
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:12])
}

// ---- two-factor recovery codes ----

// RecoveryCodes makes n one-time codes for when the authenticator app is
// lost. Show plain once; store only hashes (for example as JSON in an
// Encrypted column).
func RecoveryCodes(n int) (plain, hashes []string) {
	for range n {
		clean := strings.NewReplacer("-", "", "_", "")
		code := ""
		for len(code) < 10 {
			code += clean.Replace(strings.ToUpper(secure.RandomToken(12)))
		}
		code = code[:10]
		code = code[:5] + "-" + code[5:]
		plain = append(plain, code)
		hashes = append(hashes, codeHash(code))
	}
	return plain, hashes
}

// UseRecoveryCode checks code against the stored hashes. When it matches, it
// returns the hashes without that one; save them, because a code works once.
func UseRecoveryCode(hashes []string, code string) ([]string, bool) {
	h := codeHash(code)
	for i, stored := range hashes {
		if subtle.ConstantTimeCompare([]byte(stored), []byte(h)) == 1 {
			return append(append([]string{}, hashes[:i]...), hashes[i+1:]...), true
		}
	}
	return hashes, false
}

func codeHash(code string) string {
	code = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
	if len(code) == 10 {
		code = code[:5] + "-" + code[5:]
	}
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// ---- confirm password before important actions ----

const confirmedKey = "auth_password_confirmed_at"

// ConfirmPassword records that the user typed their password just now. Call
// it after checking the password on a "confirm password" page.
func ConfirmPassword(c *web.Context) {
	c.Session().Put(confirmedKey, time.Now().Unix())
}

// PasswordConfirmed lets a request through only when the password was
// confirmed within the last `within` (default 3 hours). Browsers go to
// confirmPath; API clients get 423. Use it for deleting an account, changing
// email, turning off 2FA and similar.
func PasswordConfirmed(confirmPath string, within time.Duration) func(http.Handler) http.Handler {
	if within <= 0 {
		within = 3 * time.Hour
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := web.SessionFrom(r.Context())
			if s != nil {
				var at int64
				switch v := s.Get(confirmedKey).(type) {
				case int64:
					at = v
				case float64: // after a JSON round trip
					at = int64(v)
				}
				if at > 0 && time.Since(time.Unix(at, 0)) < within {
					next.ServeHTTP(w, r)
					return
				}
				if r.Method == http.MethodGet {
					s.Put("auth_intended", r.URL.RequestURI())
				}
			}
			if strings.Contains(r.Header.Get("Accept"), "application/json") {
				http.Error(w, "423 password confirmation required", http.StatusLocked)
				return
			}
			http.Redirect(w, r, confirmPath, http.StatusSeeOther)
		})
	}
}

// Intended returns the page the user wanted before being sent to confirm the
// password (or fallback), and forgets it.
func Intended(c *web.Context, fallback string) string {
	s := c.Session()
	if v := s.GetString("auth_intended"); v != "" && strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") {
		s.Forget("auth_intended")
		return v
	}
	return fallback
}
