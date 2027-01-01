package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// S3 keeps files in an S3 bucket: Amazon S3, Cloudflare R2, MinIO,
// DigitalOcean Spaces, Wasabi and others that speak the same API. Requests
// are signed with AWS Signature Version 4; no SDK is needed.
//
//	disk := storage.S3{
//	    Region: "ap-southeast-1", Bucket: "toko-files",
//	    Key: config.Env("S3_KEY", ""), Secret: config.Env("S3_SECRET", ""),
//	}
//	// Cloudflare R2: Endpoint "https://<account>.r2.cloudflarestorage.com", Region "auto"
//	// MinIO:         Endpoint "http://127.0.0.1:9000", PathStyle true
type S3 struct {
	Endpoint  string // default https://s3.<Region>.amazonaws.com
	Region    string // default us-east-1
	Bucket    string
	Key       string
	Secret    string
	PathStyle bool // endpoint/bucket/name instead of bucket.endpoint/name
	// BaseURL is where files are served publicly, such as a CDN. Empty
	// means the bucket is private and URL gives a link that works for an hour.
	BaseURL string
	Client  *http.Client

	now func() time.Time // tests fix the clock
}

const emptySHA = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func (s S3) region() string {
	if s.Region == "" {
		return "us-east-1"
	}
	return s.Region
}

func (s S3) clock() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

func (s S3) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // a 301 means the region is wrong; show it instead of following
	}}
}

// object builds the address of name, after the same checks Local makes.
func (s S3) object(name string) (*url.URL, error) {
	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, "\\", "/")), "/")
	if strings.Contains(name, "..") || clean == "" {
		return nil, ErrBadName
	}
	return s.address(clean)
}

// address is the bucket's address with key appended (key "" is the bucket itself).
func (s S3) address(clean string) (*url.URL, error) {
	if s.Bucket == "" {
		return nil, ErrBadName
	}
	ep := s.Endpoint
	if ep == "" {
		ep = "https://s3." + s.region() + ".amazonaws.com"
	}
	u, err := url.Parse(strings.TrimSuffix(ep, "/"))
	if err != nil {
		return nil, err
	}
	if s.PathStyle {
		u.Path += "/" + s.Bucket + "/" + clean
	} else {
		u.Host = s.Bucket + "." + u.Host
		u.Path += "/" + clean
	}
	if clean == "" {
		u.Path = strings.TrimSuffix(u.Path, "/")
		if u.Path == "" {
			u.Path = "/"
		}
	}
	u.RawPath = uriEncode(u.Path)
	return u, nil
}

// uriEncode escapes a path the way SigV4 wants: every byte except
// A-Z a-z 0-9 - _ . ~ and /.
func uriEncode(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || strings.IndexByte("-_.~/", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func hmacSHA(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// signature makes the SigV4 signature for a request. headers holds lower-case
// names, host included; query is already in canonical form.
func (s S3) signature(method string, u *url.URL, query string, headers map[string]string, payload string, t time.Time) (sig, signed, scope string) {
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	var ch strings.Builder
	for _, k := range names {
		ch.WriteString(k + ":" + strings.TrimSpace(headers[k]) + "\n")
	}
	signed = strings.Join(names, ";")
	canonical := strings.Join([]string{method, u.EscapedPath(), query, ch.String(), signed, payload}, "\n")
	day := t.Format("20060102")
	scope = day + "/" + s.region() + "/s3/aws4_request"
	h := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + t.Format("20060102T150405Z") + "\n" + scope + "\n" + hex.EncodeToString(h[:])
	key := hmacSHA(hmacSHA(hmacSHA(hmacSHA([]byte("AWS4"+s.Secret), day), s.region()), "s3"), "aws4_request")
	return hex.EncodeToString(hmacSHA(key, toSign)), signed, scope
}

// do sends one signed request. query is in canonical form (sorted, spaces as
// %20), usually "".
func (s S3) do(ctx context.Context, method, name, query string, body io.Reader, size int64, sum string, extra map[string]string) (*http.Response, error) {
	var u *url.URL
	var err error
	if name == "" {
		u, err = s.address("") // the bucket itself
	} else {
		u, err = s.object(name)
	}
	if err != nil {
		return nil, err
	}
	t := s.clock()
	headers := map[string]string{"host": u.Host, "x-amz-content-sha256": sum, "x-amz-date": t.Format("20060102T150405Z")}
	for k, v := range extra {
		headers[k] = v
	}
	u.RawQuery = query
	sig, signed, scope := s.signature(method, u, query, headers, sum, t)
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		if k != "host" {
			req.Header.Set(k, v)
		}
	}
	if body != nil {
		req.ContentLength = size
	}
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.Key+"/"+scope+", SignedHeaders="+signed+", Signature="+sig)
	return s.client().Do(req) // #nosec G704 -- the endpoint comes from the app's settings
}

func s3Error(op, name string, res *http.Response) error {
	short, _ := io.ReadAll(io.LimitReader(res.Body, 400))
	res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return fmt.Errorf("storage: %s %s: %w", op, name, os.ErrNotExist)
	}
	return fmt.Errorf("storage: %s %s: S3 answered %d: %s", op, name, res.StatusCode, strings.TrimSpace(string(short)))
}

// CreateBucket makes the bucket, for a fresh MinIO or a test setup. A bucket
// you already own is not an error. On AWS outside us-east-1 the region is
// sent along, as AWS requires.
func (s S3) CreateBucket() error {
	var body []byte
	if r := s.region(); r != "us-east-1" && r != "auto" {
		body = []byte(`<CreateBucketConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><LocationConstraint>` + r + `</LocationConstraint></CreateBucketConfiguration>`)
	}
	sum := sha256.Sum256(body)
	var rd io.Reader
	if body != nil {
		rd = strings.NewReader(string(body))
	}
	res, err := s.do(context.Background(), http.MethodPut, "", "", rd, int64(len(body)), hex.EncodeToString(sum[:]), nil)
	if err != nil {
		return err
	}
	if res.StatusCode/100 == 2 {
		res.Body.Close()
		return nil
	}
	short, _ := io.ReadAll(io.LimitReader(res.Body, 400))
	res.Body.Close()
	if strings.Contains(string(short), "BucketAlreadyOwnedByYou") {
		return nil
	}
	return fmt.Errorf("storage: create bucket %s: S3 answered %d: %s", s.Bucket, res.StatusCode, strings.TrimSpace(string(short)))
}

// Put uploads a file. It is copied to a temporary file first so its size and
// checksum are known; S3 then rejects the upload if a byte changes on the way.
func (s S3) Put(name string, r io.Reader) error {
	tmp, err := os.CreateTemp("", "arves-s3-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	extra := map[string]string{}
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		extra["content-type"] = ct
	}
	res, err := s.do(context.Background(), http.MethodPut, name, "", tmp, size, hex.EncodeToString(h.Sum(nil)), extra)
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		return s3Error("put", name, res)
	}
	res.Body.Close()
	return nil
}

// Open downloads a file. A missing file gives an error matching os.ErrNotExist.
func (s S3) Open(name string) (io.ReadCloser, error) {
	res, err := s.do(context.Background(), http.MethodGet, name, "", nil, 0, emptySHA, nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, s3Error("open", name, res)
	}
	return res.Body, nil
}

// Delete removes a file; a missing file is not an error.
func (s S3) Delete(name string) error {
	res, err := s.do(context.Background(), http.MethodDelete, name, "", nil, 0, emptySHA, nil)
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 && res.StatusCode != http.StatusNotFound {
		return s3Error("delete", name, res)
	}
	res.Body.Close()
	return nil
}

// Exists reports whether the file is there.
func (s S3) Exists(name string) bool {
	res, err := s.do(context.Background(), http.MethodHead, name, "", nil, 0, emptySHA, nil)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// List calls each for every file whose name starts with prefix ("" for the
// whole bucket), with its size in bytes, in the order the service gives them.
// It reads the list in pages, so a big bucket does not have to fit in memory.
// An error from each stops the listing and is returned.
func (s S3) List(prefix string, each func(name string, size int64) error) error {
	token := ""
	for {
		q := url.Values{}
		q.Set("list-type", "2")
		if prefix != "" {
			q.Set("prefix", prefix)
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		query := strings.ReplaceAll(q.Encode(), "+", "%20")
		res, err := s.do(context.Background(), http.MethodGet, "", query, nil, 0, emptySHA, nil)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			err := s3Error("list", prefix, res)
			if errors.Is(err, os.ErrNotExist) { // a missing bucket is not an empty one
				return fmt.Errorf("storage: list: bucket %q not found", s.Bucket)
			}
			return err
		}
		var page struct {
			XMLName   xml.Name `xml:"ListBucketResult"`
			Truncated bool     `xml:"IsTruncated"`
			Next      string   `xml:"NextContinuationToken"`
			Files     []struct {
				Key  string `xml:"Key"`
				Size int64  `xml:"Size"`
			} `xml:"Contents"`
		}
		err = xml.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&page)
		res.Body.Close()
		if err != nil {
			return fmt.Errorf("storage: list %s: %w", prefix, err)
		}
		for _, f := range page.Files {
			if err := each(f.Key, f.Size); err != nil {
				return err
			}
		}
		if !page.Truncated {
			return nil
		}
		if page.Next == "" || page.Next == token {
			return fmt.Errorf("storage: list %s: the service cut the list short without saying where to go on", prefix)
		}
		token = page.Next
	}
}

// URL gives the public address under BaseURL, or a link that works for one
// hour when the bucket is private.
func (s S3) URL(name string) string {
	if s.BaseURL != "" {
		return strings.TrimSuffix(s.BaseURL, "/") + "/" + strings.TrimPrefix(uriEncode(path.Clean("/"+name)), "/")
	}
	link, _ := s.Presign(name, time.Hour)
	return link
}

// Presign gives a link that downloads the file without a login until it
// expires (at most 7 days), for private buckets.
func (s S3) Presign(name string, expires time.Duration) (string, error) {
	u, err := s.object(name)
	if err != nil {
		return "", err
	}
	if expires <= 0 || expires > 7*24*time.Hour {
		expires = time.Hour
	}
	t := s.clock()
	day := t.Format("20060102")
	q := url.Values{}
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", s.Key+"/"+day+"/"+s.region()+"/s3/aws4_request")
	q.Set("X-Amz-Date", t.Format("20060102T150405Z"))
	q.Set("X-Amz-Expires", strconv.Itoa(int(expires.Seconds())))
	q.Set("X-Amz-SignedHeaders", "host")
	query := strings.ReplaceAll(q.Encode(), "+", "%20")
	sig, _, _ := s.signature(http.MethodGet, u, query, map[string]string{"host": u.Host}, "UNSIGNED-PAYLOAD", t)
	return u.Scheme + "://" + u.Host + u.EscapedPath() + "?" + query + "&X-Amz-Signature=" + sig, nil
}
