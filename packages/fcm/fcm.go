// Package fcm sends push notifications to phones through Firebase Cloud
// Messaging (HTTP v1 API), with only the standard library.
//
// Install it with arves install fcm and set FCM_CREDENTIALS_FILE to the
// service account file from the Firebase console (keep it out of git), or
// make a client from a file an admin uploaded:
//
//	c, err := fcm.New(serviceAccountJSON)
//	err = c.Send(ctx, deviceToken, fcm.Message{Title: "Pesanan baru", Body: "86 Diamonds"})
//	if errors.Is(err, fcm.ErrUnregistered) {
//	    // the app was removed: forget this device token
//	}
package fcm

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/foundation"
)

// TokenURL and API are Google's addresses. Tests change them. The address
// written inside a credentials file is never used, so a crafted file cannot
// make the server call somewhere else.
var (
	TokenURL = "https://oauth2.googleapis.com/token"
	API      = "https://fcm.googleapis.com"
)

var httpClient = &http.Client{
	Timeout:       15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// ErrUnregistered means the device token is no longer valid.
var ErrUnregistered = errors.New("fcm: device token is not registered anymore")

var projectID = regexp.MustCompile(`^[a-z][a-z0-9-]{4,39}$`)

// Client sends messages for one Firebase project.
type Client struct {
	project, email string
	key            *rsa.PrivateKey

	mu      sync.Mutex
	token   string
	expires time.Time
}

// New reads a service account file (Firebase console: Project settings,
// Service accounts, Generate new private key). The key never appears in
// errors.
func New(credentials []byte) (*Client, error) {
	var f struct {
		Type        string `json:"type"`
		ProjectID   string `json:"project_id"`
		PrivateKey  string `json:"private_key"`
		ClientEmail string `json:"client_email"`
	}
	if err := json.Unmarshal(credentials, &f); err != nil || f.Type != "service_account" {
		return nil, errors.New("fcm: not a service account file")
	}
	if !projectID.MatchString(f.ProjectID) || !strings.Contains(f.ClientEmail, "@") {
		return nil, errors.New("fcm: the service account file has no valid project_id and client_email")
	}
	block, _ := pem.Decode([]byte(f.PrivateKey))
	if block == nil {
		return nil, errors.New("fcm: the service account file has no private key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("fcm: the private key cannot be read")
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("fcm: the private key is not an RSA key")
	}
	return &Client{project: f.ProjectID, email: f.ClientEmail, key: key}, nil
}

// ProjectID is the Firebase project the client sends for.
func (c *Client) ProjectID() string { return c.project }

// Message is one notification. Android shows Title and Body itself, also
// when the app is closed.
type Message struct {
	Title          string
	Body           string
	Data           map[string]string // passed to the app when tapped
	AndroidChannel string            // notification channel the app made
}

// Send delivers m to one device.
func (c *Client) Send(ctx context.Context, deviceToken string, m Message) error {
	access, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	android := map[string]any{"priority": "HIGH"}
	if m.AndroidChannel != "" {
		android["notification"] = map[string]any{"channel_id": m.AndroidChannel}
	}
	msg := map[string]any{
		"token":        deviceToken,
		"notification": map[string]string{"title": m.Title, "body": m.Body},
		"android":      android,
	}
	if len(m.Data) > 0 {
		msg["data"] = m.Data
	}
	body, err := json.Marshal(map[string]any{"message": msg})
	if err != nil {
		return err
	}
	status, answer, err := post(ctx, API+"/v1/projects/"+c.project+"/messages:send", "application/json", "Bearer "+access, body)
	if err != nil {
		return err
	}
	if status/100 == 2 {
		return nil
	}
	if status == http.StatusNotFound || bytes.Contains(answer, []byte(`"UNREGISTERED"`)) {
		return ErrUnregistered
	}
	if status == http.StatusUnauthorized {
		c.mu.Lock()
		c.token = ""
		c.mu.Unlock()
	}
	return fmt.Errorf("fcm: send answered %d: %s", status, short(answer))
}

// Check asks Google for an access token, to tell an admin right away when
// the uploaded key does not work.
func (c *Client) Check(ctx context.Context) error {
	_, err := c.accessToken(ctx)
	return err
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}
	now := time.Now().Unix()
	claims, err := json.Marshal(map[string]any{
		"iss": c.email, "scope": "https://www.googleapis.com/auth/firebase.messaging",
		"aud": TokenURL, "iat": now, "exp": now + 3600,
	})
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding.EncodeToString
	unsigned := enc([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc(claims)
	sum := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {unsigned + "." + enc(sig)}}
	status, answer, err := post(ctx, TokenURL, "application/x-www-form-urlencoded", "", []byte(form.Encode()))
	if err != nil {
		return "", err
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if status/100 != 2 || json.Unmarshal(answer, &out) != nil || out.AccessToken == "" {
		return "", fmt.Errorf("fcm: Google refused the service account (%d): %s", status, short(answer))
	}
	c.token = out.AccessToken
	c.expires = time.Now().Add(time.Duration(max(out.ExpiresIn-120, 60)) * time.Second)
	return c.token, nil
}

func post(ctx context.Context, address, contentType, auth string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", contentType)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := httpClient.Do(req) // #nosec G704 -- the address is Google's, fixed above
	if err != nil {
		return 0, nil, fmt.Errorf("fcm: %s: %w", req.URL.Host, err)
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	return res.StatusCode, answer, err
}

func short(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// Android is what an Android app needs to register with Firebase at run
// time, taken from google-services.json. These values are not secret: they
// are inside every app built with that file.
type Android struct {
	ProjectID string `json:"project_id"`
	SenderID  string `json:"sender_id"`
	AppID     string `json:"app_id"`
	APIKey    string `json:"api_key"`
}

// AndroidConfig reads google-services.json for the app with packageName, so
// the admin can upload it and the APK does not need to be built again.
func AndroidConfig(googleServices []byte, packageName string) (Android, error) {
	var f struct {
		ProjectInfo struct {
			ProjectNumber string `json:"project_number"`
			ProjectID     string `json:"project_id"`
		} `json:"project_info"`
		Client []struct {
			ClientInfo struct {
				AppID   string `json:"mobilesdk_app_id"`
				Android struct {
					Package string `json:"package_name"`
				} `json:"android_client_info"`
			} `json:"client_info"`
			APIKey []struct {
				Current string `json:"current_key"`
			} `json:"api_key"`
		} `json:"client"`
	}
	if err := json.Unmarshal(googleServices, &f); err != nil || f.ProjectInfo.ProjectID == "" || f.ProjectInfo.ProjectNumber == "" {
		return Android{}, errors.New("fcm: not a google-services.json file")
	}
	for _, cl := range f.Client {
		if cl.ClientInfo.Android.Package != packageName || cl.ClientInfo.AppID == "" || len(cl.APIKey) == 0 || cl.APIKey[0].Current == "" {
			continue
		}
		return Android{ProjectID: f.ProjectInfo.ProjectID, SenderID: f.ProjectInfo.ProjectNumber, AppID: cl.ClientInfo.AppID, APIKey: cl.APIKey[0].Current}, nil
	}
	return Android{}, fmt.Errorf("fcm: google-services.json has no Android app with package name %s", packageName)
}

var (
	defaultMu sync.RWMutex
	def       *Client
)

// Default is the client made from FCM_CREDENTIALS_FILE, or nil.
func Default() *Client {
	defaultMu.RLock()
	defer defaultMu.RUnlock()
	return def
}

// Register loads FCM_CREDENTIALS_FILE when set. arves install fcm calls it
// from app/providers/providers.go. A broken file is logged, not fatal.
func Register(app *foundation.App) {
	path := config.Env("FCM_CREDENTIALS_FILE", "")
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- the path comes from the app's own .env
	if err == nil {
		var c *Client
		if c, err = New(raw); err == nil {
			defaultMu.Lock()
			def = c
			defaultMu.Unlock()
			return
		}
	}
	app.Logger.Error("fcm: FCM_CREDENTIALS_FILE cannot be used", "error", err)
}
