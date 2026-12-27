package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arves-go/secure"
	"github.com/Ardiputra614/arves-go/web"
)

// Email verification: send VerifyURL in an email after register, check the
// link with CheckVerifyLink, and guard pages with Verified.
//
//	link := auth.VerifyURL(app.Keys, app.Config.URL, u.ID, u.Email, time.Hour)
//	...
//	r.Group("/akun", func(g *router.Router) {
//	    g.Use(auth.Required("/login"), auth.Verified("/email/verify", isVerified))
//	})

// VerifyURL returns a signed link, valid for ttl, that proves the user owns
// email. The link stops working when the email changes.
func VerifyURL(keys *secure.Keyring, baseURL string, userID int64, email string, ttl time.Duration) string {
	path := "/email/verify/" + strconv.FormatInt(userID, 10) + "/" + emailHash(email)
	return strings.TrimSuffix(baseURL, "/") + keys.SignURL(path, ttl)
}

// CheckVerifyLink reports whether the request is an untouched, unexpired
// verify link for this user and this email.
func CheckVerifyLink(keys *secure.Keyring, r *http.Request, userID int64, email string) bool {
	want := "/email/verify/" + strconv.FormatInt(userID, 10) + "/" + emailHash(email)
	return r.URL.Path == want && keys.CheckURL(r.URL)
}

func emailHash(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:12])
}

// Verified lets through users whose email is verified. isVerified reads that
// from your users table. Browsers go to notice; API clients get 403.
// Put it after Required.
//
//go:noinline
func Verified(notice string, isVerified func(c *web.Context) (bool, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, err := isVerified(web.NewContext(nil, w, r))
			if err != nil {
				http.Error(w, "500 internal server error", http.StatusInternalServerError)
				return
			}
			if ok {
				next.ServeHTTP(w, r)
				return
			}
			if strings.Contains(r.Header.Get("Accept"), "application/json") || r.Header.Get("Authorization") != "" {
				http.Error(w, "403 email not verified", http.StatusForbidden)
				return
			}
			http.Redirect(w, r, notice, http.StatusSeeOther)
		})
	}
}
