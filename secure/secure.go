// Package secure encrypts and signs data with APP_KEY. Old keys listed in
// APP_PREVIOUS_KEYS still decrypt and verify, so keys can be rotated without
// logging everyone out or losing encrypted columns.
package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// ErrInvalid means the data was changed, expired, or made with an unknown key.
var ErrInvalid = errors.New("secure: data is invalid or was changed")

// Keyring holds the current key and older keys that are still accepted.
type Keyring struct {
	keys [][]byte // keys[0] is current
}

// ParseKey reads "base64:..." (from arves key:generate) or a raw string of at
// least 32 bytes.
func ParseKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, ok := strings.CutPrefix(s, "base64:"); ok {
		k, err := base64.StdEncoding.DecodeString(b)
		if err != nil {
			return nil, err
		}
		s = string(k)
	}
	if len(s) < 32 {
		return nil, fmt.Errorf("secure: key must be at least 32 bytes")
	}
	h := sha256.Sum256([]byte(s))
	return h[:], nil
}

// NewKeyring builds a keyring from APP_KEY and a comma separated list of old keys.
func NewKeyring(current string, previous string) (*Keyring, error) {
	k, err := ParseKey(current)
	if err != nil {
		return nil, err
	}
	r := &Keyring{keys: [][]byte{k}}
	for _, p := range strings.Split(previous, ",") {
		if strings.TrimSpace(p) == "" {
			continue
		}
		pk, err := ParseKey(p)
		if err != nil {
			return nil, err
		}
		r.keys = append(r.keys, pk)
	}
	return r, nil
}

// derive gives a separate key per purpose, so a signature can never be reused
// as an encryption key.
func derive(key []byte, purpose string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(purpose))
	return m.Sum(nil)
}

// Encrypt seals plain with AES-256-GCM. The result is URL-safe text.
func (r *Keyring) Encrypt(plain []byte) (string, error) {
	block, err := aes.NewCipher(derive(r.keys[0], "encrypt"))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(gcm.Seal(nonce, nonce, plain, nil)), nil
}

// Decrypt opens text made by Encrypt with the current or an older key.
func (r *Keyring) Decrypt(text string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(text)
	if err != nil {
		return nil, ErrInvalid
	}
	for _, k := range r.keys {
		block, _ := aes.NewCipher(derive(k, "encrypt"))
		gcm, _ := cipher.NewGCM(block)
		if len(raw) < gcm.NonceSize() {
			return nil, ErrInvalid
		}
		if out, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil); err == nil {
			return out, nil
		}
	}
	return nil, ErrInvalid
}

// Sign returns an HMAC-SHA256 signature of msg.
func (r *Keyring) Sign(msg string) string {
	return base64.RawURLEncoding.EncodeToString(mac(r.keys[0], msg))
}

// Verify checks a signature made by Sign with any accepted key.
func (r *Keyring) Verify(msg, sig string) bool {
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return false
	}
	for _, k := range r.keys {
		if hmac.Equal(got, mac(k, msg)) {
			return true
		}
	}
	return false
}

func mac(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, derive(key, "sign"))
	m.Write([]byte(msg))
	return m.Sum(nil)
}

// SignURL adds expires and signature query values to a path, for links in
// emails such as "verify your email" or "download invoice".
func (r *Keyring) SignURL(path string, ttl time.Duration) string {
	u, _ := url.Parse(path)
	q := u.Query()
	q.Del("signature")
	q.Set("expires", strconv.FormatInt(time.Now().Add(ttl).Unix(), 10))
	u.RawQuery = q.Encode()
	sig := r.Sign(u.RequestURI())
	q.Set("signature", sig)
	u.RawQuery = q.Encode()
	return u.String()
}

// CheckURL reports whether a signed URL is untouched and not expired.
func (r *Keyring) CheckURL(u *url.URL) bool {
	q := u.Query()
	sig := q.Get("signature")
	exp, err := strconv.ParseInt(q.Get("expires"), 10, 64)
	if sig == "" || err != nil || time.Now().Unix() > exp {
		return false
	}
	q.Del("signature")
	c := *u
	c.RawQuery = q.Encode()
	return r.Verify(c.RequestURI(), sig)
}

// RandomToken returns n random bytes as URL-safe text.
func RandomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ---- default keyring and encrypted columns ----

var def atomic.Pointer[Keyring]

// SetDefault sets the keyring used by Encrypted columns. foundation calls it.
func SetDefault(r *Keyring) { def.Store(r) }

// Default returns the keyring set by SetDefault, or nil.
func Default() *Keyring { return def.Load() }

// Encrypted is a text column stored encrypted in the database. Use it for
// personal data such as phone numbers or ID numbers:
//
//	Phone secure.Encrypted `db:"phone"`
type Encrypted string

// Value encrypts before saving.
func (e Encrypted) Value() (driver.Value, error) {
	r := Default()
	if r == nil {
		return nil, errors.New("secure: no APP_KEY set for encrypted columns")
	}
	return r.Encrypt([]byte(e))
}

// Scan decrypts after reading.
func (e *Encrypted) Scan(src any) error {
	var s string
	switch v := src.(type) {
	case nil:
		*e = ""
		return nil
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("secure: cannot read %T as encrypted text", src)
	}
	r := Default()
	if r == nil {
		return errors.New("secure: no APP_KEY set for encrypted columns")
	}
	b, err := r.Decrypt(s)
	if err != nil {
		return err
	}
	*e = Encrypted(b)
	return nil
}
