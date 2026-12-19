package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// NewTOTPSecret makes a secret for an authenticator app (Google
// Authenticator, Aegis, 1Password). Store it encrypted (secure.Encrypted).
func NewTOTPSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}

// TOTPURL is the otpauth:// link to show as a QR code.
func TOTPURL(issuer, account, secret string) string {
	v := url.Values{"secret": {secret}, "issuer": {issuer}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + v.Encode()
}

// TOTPCode returns the 6-digit code for a time.
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", err
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(t.Unix()/30))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000), nil
}

// VerifyTOTP checks a code, allowing one step of clock drift each way.
// It does not stop the same code being used twice within its 90 seconds; for
// login use VerifyTOTPStep and store the step it returns.
func VerifyTOTP(secret, code string) bool {
	_, ok := VerifyTOTPStep(secret, code, 0)
	return ok
}

// VerifyTOTPStep checks a code and refuses any code from a time step at or
// before lastStep, so a code that was already used (for example one seen over
// someone's shoulder) cannot log in again. Store the returned step for the
// user (a BIGINT column such as totp_last_step, starting at 0) and pass it on
// the next check:
//
//	step, ok := auth.VerifyTOTPStep(secret, code, u.TOTPLastStep)
//	if !ok { ... }
//	u.TOTPLastStep = step // save
func VerifyTOTPStep(secret, code string, lastStep int64) (int64, bool) {
	return verifyTOTPAt(secret, code, lastStep, time.Now())
}

func verifyTOTPAt(secret, code string, lastStep int64, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return 0, false
	}
	step := now.Unix() / 30
	for _, s := range []int64{step, step - 1, step + 1} {
		if s <= lastStep {
			continue
		}
		want, err := TOTPCode(secret, time.Unix(s*30, 0))
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return s, true
		}
	}
	return 0, false
}
