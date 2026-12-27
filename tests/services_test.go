package tests

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/backup"
	"github.com/Ardiputra614/arves-go/cache"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/lang"
	"github.com/Ardiputra614/arves-go/mail"
	"github.com/Ardiputra614/arves-go/middleware"
	"github.com/Ardiputra614/arves-go/notify"
	"github.com/Ardiputra614/arves-go/queue"
	"github.com/Ardiputra614/arves-go/realtime"
	"github.com/Ardiputra614/arves-go/router"
	"github.com/Ardiputra614/arves-go/schedule"
	"github.com/Ardiputra614/arves-go/seo"
	"github.com/Ardiputra614/arves-go/storage"
	"github.com/Ardiputra614/arves-go/web"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func init() {
	queue.RegisterMigrations()
	notify.RegisterMigrations()
	auth.RegisterMigrations()
	migrate.Register("0000_00_00_000030_create_api_tokens",
		func(s *migrate.Schema) error {
			return s.Create("api_tokens", func(t *migrate.Table) {
				t.ID()
				t.ForeignID("user_id")
				t.String("name")
				t.String("token_hash", 64).Unique()
				t.DateTime("last_used_at").Nullable()
				t.DateTime("expires_at").Nullable()
				t.Timestamps()
			})
		}, func(s *migrate.Schema) error { return s.Drop("api_tokens") })
}

func openDB(t *testing.T, file string) *database.DB {
	t.Helper()
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared"
	if file != "" {
		dsn = "file:" + file
	}
	sqldb, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { sqldb.Close() })
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("main", sqldb, d)
	if _, err := migrate.Up(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPasswordAndTOTP(t *testing.T) {
	h, _ := auth.Hash("rahasia123")
	if !auth.Check(h, "rahasia123") || auth.Check(h, "salah") || strings.Contains(h, "rahasia") {
		t.Fatal("password hashing")
	}
	secret := auth.NewTOTPSecret()
	code, _ := auth.TOTPCode(secret, time.Now())
	if !auth.VerifyTOTP(secret, code) || auth.VerifyTOTP(secret, "000000") && code != "000000" {
		t.Fatal("totp")
	}
	if !strings.HasPrefix(auth.TOTPURL("Toko", "a@b.c", secret), "otpauth://totp/") {
		t.Error("totp url")
	}
	// RFC 6238 test vector (SHA1, secret "12345678901234567890", t=59 -> 287082)
	if c, _ := auth.TOTPCode("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", time.Unix(59, 0)); c != "287082" {
		t.Errorf("rfc vector = %s", c)
	}
}

func newApp(t *testing.T) *foundation.App {
	cfg := config.App{Name: "T", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "en", Timezone: "UTC", Port: 8080}
	a, err := foundation.New(cfg, foundation.Options{Logger: quiet})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSessionLoginGateAndTokens(t *testing.T) {
	db := openDB(t, "")
	a := newApp(t)
	auth.Define("post.edit", func(c *web.Context, uid int64, s any) bool { return s.(int64) == uid })
	a.Router.Get("/login", func(c *web.Context) error { auth.Login(c, 7); return c.Text(200, "ok") })
	a.Router.Group("/me", func(g *router.Router) {
		g.Use(auth.Required("/login"))
		g.Get("/", func(c *web.Context) error {
			if err := auth.Authorize(c, "post.edit", int64(7)); err != nil {
				return err
			}
			if auth.Can(c, "post.edit", int64(8)) || auth.Can(c, "unknown", nil) {
				return c.Text(500, "gate too open")
			}
			return c.Text(200, "hello "+strconv.FormatInt(auth.ID(c), 10))
		})
	})
	h := a.Handler()
	var cookies []*http.Cookie
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if cs := w.Result().Cookies(); len(cs) > 0 {
			cookies = cs
		}
		return w
	}
	if w := get("/me/"); w.Code != 303 || w.Header().Get("Location") != "/login" {
		t.Fatalf("guest should go to login: %d", w.Code)
	}
	get("/login")
	if w := get("/me/"); w.Code != 200 || w.Body.String() != "hello 7" {
		t.Fatalf("logged in: %d %s", w.Code, w.Body.String())
	}

	plain, err := auth.IssueToken(context.Background(), db, 42, "cli", time.Hour)
	if err != nil || !strings.HasPrefix(plain, "arv_") {
		t.Fatal(plain, err)
	}
	api := auth.Bearer(db)(auth.Required("")(a.Kernel.Serve(func(c *web.Context) error {
		return c.Text(200, strconv.FormatInt(auth.ID(c), 10))
	})))
	call := func(header string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		return w
	}
	if w := call("Bearer " + plain); w.Code != 200 || w.Body.String() != "42" {
		t.Errorf("valid token: %d %s", w.Code, w.Body.String())
	}
	if w := call("Bearer arv_fake"); w.Code != 401 {
		t.Errorf("fake token: %d", w.Code)
	}
	if w := call(""); w.Code != 401 {
		t.Errorf("no token: %d", w.Code)
	}
	auth.RevokeToken(context.Background(), db, plain)
	if w := call("Bearer " + plain); w.Code != 401 {
		t.Errorf("revoked token: %d", w.Code)
	}

	// a password change revokes every token of that user, and only theirs
	a1, _ := auth.IssueToken(context.Background(), db, 42, "phone", time.Hour)
	a2, _ := auth.IssueToken(context.Background(), db, 42, "laptop", time.Hour)
	other, _ := auth.IssueToken(context.Background(), db, 43, "other", time.Hour)
	if n, err := auth.RevokeTokens(context.Background(), db, 42); err != nil || n != 2 {
		t.Fatalf("RevokeTokens: %d %v", n, err)
	}
	for _, tok := range []string{a1, a2} {
		if w := call("Bearer " + tok); w.Code != 401 {
			t.Errorf("token still works after RevokeTokens: %d", w.Code)
		}
	}
	if w := call("Bearer " + other); w.Code != 200 || w.Body.String() != "43" {
		t.Errorf("another user's token was revoked: %d %s", w.Code, w.Body.String())
	}
}

func TestCacheRemember(t *testing.T) {
	c := cache.NewMemory()
	calls := 0
	get := func() (int, error) {
		return cache.Remember(context.Background(), c, "k", time.Minute, func() (int, error) { calls++; return 5, nil })
	}
	get()
	v, _ := get()
	if v != 5 || calls != 1 {
		t.Errorf("v=%d calls=%d", v, calls)
	}
	cache.Remember(context.Background(), c, "e", time.Minute, func() (int, error) { return 0, errors.New("x") })
	if _, ok, _ := c.Get(context.Background(), "e"); ok {
		t.Error("errors must not be cached")
	}
}

func TestSEO(t *testing.T) {
	tags := string(seo.Meta{Title: `Kopi "Enak" <b>`, Description: strings.Repeat("a", 200), Canonical: "https://toko.id/kopi"}.Tags())
	if strings.Contains(tags, "<b>") || !strings.Contains(tags, `rel="canonical"`) || strings.Contains(tags, strings.Repeat("a", 158)) {
		t.Errorf("tags: %s", tags)
	}
	w := httptest.NewRecorder()
	seo.Robots(false, "")(w, httptest.NewRequest("GET", "/robots.txt", nil))
	if !strings.Contains(w.Body.String(), "Disallow: /") {
		t.Error("non-production robots must block crawlers")
	}
	w = httptest.NewRecorder()
	seo.Sitemap(func(*http.Request) ([]seo.URL, error) { return []seo.URL{{Loc: "https://toko.id/"}}, nil })(w, httptest.NewRequest("GET", "/sitemap.xml", nil))
	if !strings.Contains(w.Body.String(), "<loc>https://toko.id/</loc>") {
		t.Errorf("sitemap: %s", w.Body.String())
	}
}

func TestMailBuildAndLog(t *testing.T) {
	raw, err := mail.Build(mail.Message{From: "a@toko.id", To: []string{"b@x.id"}, Subject: "Halo ✓", Text: "teks", HTML: "<p>html</p>"})
	if err != nil || !strings.Contains(string(raw), "multipart/alternative") || !strings.Contains(string(raw), "=?utf-8?") {
		t.Fatalf("build: %v\n%s", err, raw)
	}
	l := &mail.Log{}
	l.Send(context.Background(), mail.Message{To: []string{"x@y.z"}, Subject: "s"})
	if len(l.Sent) != 1 {
		t.Error("log mailer")
	}
	s := &mail.SMTP{Host: "127.0.0.1", Port: "1"}
	if err := s.Send(context.Background(), mail.Message{To: []string{"x@y.z"}, Subject: "a\r\nBcc: evil@x"}); err == nil || !strings.Contains(err.Error(), "line break") {
		t.Errorf("header injection: %v", err)
	}
}

func TestDatabaseQueue(t *testing.T) {
	db := openDB(t, "")
	var ok, bad atomic.Int32
	queue.Register("good", func(ctx context.Context, p []byte) error { ok.Add(1); return nil })
	queue.Register("bad", func(ctx context.Context, p []byte) error { bad.Add(1); return errors.New("nope") })
	q := queue.NewDatabase(db, queue.Options{MaxTries: 2, Backoff: time.Millisecond, Logger: quiet})
	ctx := context.Background()
	q.Push(ctx, "good", map[string]int{"id": 1}, 0)
	q.Push(ctx, "bad", nil, 0)
	q.Push(ctx, "good", nil, time.Hour) // not yet
	for i := 0; i < 10; i++ {
		q.RunNext(ctx)
		time.Sleep(3 * time.Millisecond)
	}
	if ok.Load() != 1 || bad.Load() != 2 {
		t.Errorf("ok=%d bad=%d", ok.Load(), bad.Load())
	}
	if n, _ := database.For[queue.FailedJob](db).Count(ctx); n != 1 {
		t.Errorf("failed jobs = %d", n)
	}
	if n, _ := database.For[queue.Job](db).Count(ctx); n != 1 {
		t.Errorf("waiting jobs = %d", n)
	}
}

func TestMemoryQueue(t *testing.T) {
	done := make(chan struct{})
	queue.Register("mem", func(ctx context.Context, p []byte) error { close(done); return nil })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q := queue.NewMemory(ctx, queue.Options{Logger: quiet})
	q.Push(ctx, "mem", nil, 0)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("job did not run")
	}
}

func TestSchedule(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Jakarta")
	s := schedule.New(loc, quiet)
	noop := func(context.Context) error { return nil }
	s.Call("daily", noop).DailyAt("07:00")
	s.Call("five", noop).EveryFiveMinutes()
	s.Call("monday", noop).WeeklyOn(time.Monday, "08:30")
	s.Call("range", noop).Cron("0 9-17/4 * * 1-5")
	at := func(v string) []string {
		tm, _ := time.ParseInLocation("2006-01-02 15:04", v, loc)
		var names []string
		for _, task := range s.Due(tm) {
			names = append(names, task.Name)
		}
		return names
	}
	if got := strings.Join(at("2026-12-21 07:00"), ","); got != "daily,five" {
		t.Errorf("07:00 monday = %s", got)
	}
	if got := strings.Join(at("2026-12-21 08:30"), ","); got != "five,monday" {
		t.Errorf("08:30 monday = %s", got)
	}
	if got := strings.Join(at("2026-12-21 13:00"), ","); got != "five,range" {
		t.Errorf("13:00 monday = %s", got)
	}
	if got := at("2026-12-20 13:00"); len(got) != 1 {
		t.Errorf("13:00 sunday = %v", got)
	}
	if _, err := schedule.ParseCron("61 * * * *"); err == nil {
		t.Error("bad cron accepted")
	}
}

func TestRealtimeSSE(t *testing.T) {
	a := newApp(t)
	hub := realtime.NewHub()
	a.Router.Get("/rt", hub.Handler(nil))
	srv := httptest.NewServer(a.Handler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/rt?channel=orders")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %s", ct)
	}
	for i := 0; i < 50 && hub.Count("orders") == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	hub.Publish("orders", "created", map[string]int{"id": 9})
	rd := bufio.NewReader(resp.Body)
	got := ""
	for i := 0; i < 6; i++ {
		line, _ := rd.ReadString('\n')
		got += line
		if strings.Contains(got, `data: {"id":9}`) {
			break
		}
	}
	if !strings.Contains(got, "event: created") || !strings.Contains(got, `data: {"id":9}`) {
		t.Fatalf("stream: %q", got)
	}
}

func TestStorageRefusesTraversal(t *testing.T) {
	d := storage.Local{Root: t.TempDir(), BaseURL: "/files"}
	if err := d.Put("a/b.txt", strings.NewReader("isi")); err != nil {
		t.Fatal(err)
	}
	if !d.Exists("a/b.txt") || d.URL("a/b.txt") != "/files/a/b.txt" {
		t.Error("put/exists/url")
	}
	for _, bad := range []string{"../x", "a/../../x", "..\\x", ""} {
		if err := d.Put(bad, strings.NewReader("x")); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSQLiteBackupAndRestore(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.db")
	db := openDB(t, file)
	ctx := context.Background()
	notify.Database(db)(ctx, notify.Message{UserID: 1, Title: "Halo", Body: "isi"})
	path, err := backup.Run(ctx, db, backup.Options{Dir: filepath.Join(dir, "bk"), Keep: 2, DSN: "file:" + file})
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(path); err != nil || st.Size() == 0 {
		t.Fatalf("backup file: %v", err)
	}
	target := filepath.Join(dir, "restored.db")
	if err := backup.Restore(ctx, db, path, target, backup.Options{}); err != nil {
		t.Fatal(err)
	}
	rdb := openDB(t, target)
	list, err := notify.Unread(ctx, rdb, 1)
	if err != nil || len(list) != 1 || list[0].Title != "Halo" {
		t.Errorf("restored data: %+v %v", list, err)
	}
}

func TestLangAndMaintenance(t *testing.T) {
	lang.Load(fstest.MapFS{"en.json": {Data: []byte(`{"hi":"Hello, %s"}`)}, "id.json": {Data: []byte(`{"hi":"Halo, %s"}`)}})
	if lang.T("id", "hi", "Ardi") != "Halo, Ardi" || lang.T("fr", "hi", "A") != "Hello, A" || lang.T("id", "nope") != "nope" {
		t.Error("translations")
	}
	file := filepath.Join(t.TempDir(), "down")
	h := middleware.Maintenance(file)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("up")) }))
	get := func(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if get("/", nil).Code != 200 {
		t.Fatal("site should be up")
	}
	os.WriteFile(file, []byte("rahasia"), 0o600)
	time.Sleep(1100 * time.Millisecond)
	if w := get("/", nil); w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Errorf("down: %d", w.Code)
	}
	for _, p := range []string{"/health", "/healthz", "/livez"} {
		if get(p, nil).Code != 200 {
			t.Errorf("%s stays up", p)
		}
	}
	if get("/healthy", nil).Code != 503 || get("/health/x", nil).Code != 503 {
		t.Error("only the exact health paths stay up")
	}
	w := get("/?secret=rahasia", nil)
	c := w.Result().Cookies()
	if w.Code != 303 || len(c) == 0 || get("/", c[0]).Code != 200 {
		t.Error("secret bypass")
	}
}

// Regression: restoring over a live SQLite file in WAL mode must not let the
// old -wal journal be replayed into the restored database, must keep the old
// files, and a damaged backup must change nothing.
func TestSQLiteRestoreOverWALDatabase(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.db")
	db := openDB(t, file)
	ctx := context.Background()
	if _, err := db.Exec(ctx, "PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	notify.Database(db)(ctx, notify.Message{UserID: 1, Title: "sebelum backup", Body: "x"})
	path, err := backup.Run(ctx, db, backup.Options{Dir: filepath.Join(dir, "bk"), DSN: "file:" + file})
	if err != nil {
		t.Fatal(err)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "bk", "*.part")); len(matches) != 0 {
		t.Fatalf("a finished backup must not leave .part files: %v", matches)
	}
	notify.Database(db)(ctx, notify.Message{UserID: 1, Title: "sesudah backup", Body: "x"})
	if _, err := os.Stat(file + "-wal"); err != nil {
		t.Fatalf("the test needs a -wal file: %v", err)
	}

	// A damaged backup is refused and the live files stay as they are.
	bad := filepath.Join(dir, "bk", "rusak.sqlite.gz")
	if err := os.WriteFile(bad, []byte("bukan gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := backup.Restore(ctx, db, bad, file, backup.Options{}); err == nil {
		t.Fatal("a damaged backup must be refused")
	}
	if _, err := os.Stat(file + ".restore"); err == nil {
		t.Fatal("a refused restore must not leave a .restore file")
	}

	if err := backup.Restore(ctx, db, path, file, backup.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file + "-wal"); err == nil {
		t.Fatal("the old -wal file must be moved away with the old database")
	}
	kept, _ := filepath.Glob(file + ".before-restore-*")
	if len(kept) < 2 {
		t.Fatalf("the old database and its -wal should be kept, got %v", kept)
	}
	rdb := openDB(t, file)
	list, err := notify.Unread(ctx, rdb, 1)
	if err != nil || len(list) != 1 || list[0].Title != "sebelum backup" {
		t.Fatalf("restored data must be the backup's, got %+v %v", list, err)
	}
}
