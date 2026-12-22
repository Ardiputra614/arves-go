package panel_test

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"io/fs"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Ardiputra614/arves-go/arvestest"
	"github.com/Ardiputra614/arves-go/auth"
	"github.com/Ardiputra614/arves-go/config"
	"github.com/Ardiputra614/arves-go/database"
	"github.com/Ardiputra614/arves-go/database/migrate"
	"github.com/Ardiputra614/arves-go/foundation"
	"github.com/Ardiputra614/arves-go/panel"
	"github.com/Ardiputra614/arves-go/web"
)

type Banner struct {
	database.Model
	Title string  `db:"title"`
	Photo string  `db:"photo"`
	Brief *string `db:"brief"`
}

func init() {
	migrate.Register("2026_01_01_000002_create_banners", func(s *migrate.Schema) error {
		return s.Create("banners", func(t *migrate.Table) {
			t.ID()
			t.String("title")
			t.String("photo").Default("")
			t.String("brief").Nullable()
			t.Timestamps()
		})
	}, func(s *migrate.Schema) error { return s.Drop("banners") })
}

var (
	png   = "\x89PNG\r\n\x1a\n" + strings.Repeat("0", 64)
	pdf   = "%PDF-1.4\n" + strings.Repeat("0", 64)
	token = regexp.MustCompile(`name="csrf-token" content="([^"]+)"`)
)

// upload posts a multipart form as the panel form does.
func upload(t *testing.T, c *arvestest.Client, path string, fields, files map[string]string) *arvestest.Response {
	t.Helper()
	m := token.FindStringSubmatch(c.Get("/admin").AssertOK().Body)
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	w.WriteField("_token", m[1])
	for k, v := range fields {
		w.WriteField(k, v)
	}
	for k, content := range files {
		part, _ := w.CreateFormFile(k, "evil.html") // the name must not matter
		part.Write([]byte(content))
	}
	w.Close()
	req := httptest.NewRequest("POST", path, &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return c.Do(req)
}

func stored(t *testing.T) (names []string) {
	t.Helper()
	filepath.WalkDir("storage/uploads", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, p)
		}
		return nil
	})
	return names
}

func TestPanelUploadAndSettings(t *testing.T) {
	old, _ := os.Getwd()
	if err := os.Chdir(t.TempDir()); err != nil { // the default disk is storage/uploads
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })

	ctx := context.Background()
	sqldb, _ := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	sqldb.SetMaxOpenConns(1)
	t.Cleanup(func() { sqldb.Close() })
	d, _ := database.DialectFor("sqlite")
	db := database.Wrap("main", sqldb, d)
	if _, err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	cfg := config.App{Name: "Toko", Env: "testing", Key: "base64:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=", Lang: "en", Timezone: "UTC", Port: 8080, Debug: true}
	app, err := foundation.New(cfg, foundation.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	app.DB = db
	auth.Define("panel.access", func(c *web.Context, uid int64, _ any) bool { return uid == 1 })
	auth.Define("locked.update", func(c *web.Context, uid int64, _ any) bool { return false })
	app.Router.Get("/login", func(c *web.Context) error { auth.Login(c, 1); return c.Text(200, "ok") })
	p := panel.New(app, panel.Config{})
	panel.Add(p, panel.Resource[Banner]{
		Label: "Banner",
		Table: []*panel.Column{panel.Text("title")},
		Form: []*panel.Field{
			panel.TextInput("title").Required(),
			panel.ImageInput("photo").Dir("banners").Required(),
			panel.FileInput("brief").MaxSize(1000),
		},
	})
	p.AddSettings(panel.Settings{Form: []*panel.Field{
		panel.TextInput("shop_name").Label("Nama toko").Required(),
		panel.MoneyInput("min_order"),
		panel.ImageInput("logo"),
	}})
	p.AddSettings(panel.Settings{Slug: "locked", Label: "Terkunci", Form: []*panel.Field{panel.TextInput("secret")}})
	p.Mount()
	c := arvestest.New(t, app.Handler())
	c.Get("/login")

	c.Get("/admin/banners/create").AssertOK().AssertSee(`enctype="multipart/form-data"`, `type="file" name="photo"`)

	// Refused uploads leave nothing behind: wrong type, too big, missing, or
	// another field of the form is wrong.
	upload(t, c, "/admin/banners", map[string]string{"title": "A"}, map[string]string{"photo": "<html><script>x</script>"}).
		AssertStatus(422).AssertSee("jenis file tidak diizinkan")
	upload(t, c, "/admin/banners", map[string]string{"title": "A"}, map[string]string{"photo": png, "brief": pdf + strings.Repeat("0", 2000)}).
		AssertStatus(422).AssertSee("file terlalu besar")
	upload(t, c, "/admin/banners", map[string]string{"title": "A"}, nil).AssertStatus(422).AssertSee("wajib diisi")
	upload(t, c, "/admin/banners", map[string]string{"title": ""}, map[string]string{"photo": png}).AssertStatus(422)
	// A typed file name is not a file.
	upload(t, c, "/admin/banners", map[string]string{"title": "A", "photo": "../../etc/passwd"}, nil).AssertStatus(422)
	if n := stored(t); len(n) != 0 {
		t.Fatalf("refused forms stored %v", n)
	}

	upload(t, c, "/admin/banners", map[string]string{"title": "A"}, map[string]string{"photo": png, "brief": pdf}).AssertRedirect("/admin/banners")
	row, err := database.For[Banner](db).First(ctx)
	if err != nil || !strings.HasPrefix(row.Photo, "banners/") || !strings.HasSuffix(row.Photo, ".png") || row.Brief == nil || !strings.HasSuffix(*row.Brief, ".pdf") {
		t.Fatalf("saved %+v %v", row, err)
	}
	res := c.Get("/admin/files/" + row.Photo).AssertOK()
	if res.Body != png || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("served %q %q", res.Header.Get("Content-Type"), res.Body)
	}
	c.Get("/admin/files/banners").AssertStatus(404)
	c.Get("/admin/files/..%2F..%2Fgo.mod").AssertStatus(404)
	arvestest.New(t, app.Handler()).Get("/admin/files/" + row.Photo).AssertStatus(303) // guests cannot open it

	edit := "/admin/banners/1"
	c.Get(edit+"/edit").AssertOK().AssertSee(`src="/admin/files/`+row.Photo+`"`, `name="brief__remove"`).AssertDontSee(`name="photo__remove"`)
	// Saving without a new file keeps it; "remove" empties an optional one.
	upload(t, c, edit, map[string]string{"title": "B", "brief__remove": "1", "photo__remove": "1"}, nil).AssertStatus(422)
	upload(t, c, edit, map[string]string{"title": "B", "brief__remove": "1"}, nil).AssertRedirect("/admin/banners")
	after, _ := database.For[Banner](db).First(ctx)
	if after.Title != "B" || after.Photo != row.Photo || after.Brief != nil {
		t.Fatalf("updated %+v", after)
	}

	// Settings.
	c.Get("/admin").AssertSee("Pengaturan", "/admin/settings").AssertDontSee("/admin/settings/create")
	c.Get("/admin/settings").AssertOK().AssertSee("Nama toko")
	upload(t, c, "/admin/settings", map[string]string{"shop_name": ""}, nil).AssertStatus(422)
	upload(t, c, "/admin/settings", map[string]string{"shop_name": "Toko Arve", "min_order": "25.000"}, map[string]string{"logo": png}).AssertRedirect("/admin/settings")
	all, err := panel.AllSettings(ctx, db)
	if err != nil || all["shop_name"] != "Toko Arve" || all["min_order"] != "25000" || all["logo"] == "" {
		t.Fatalf("settings %v %v", all, err)
	}
	upload(t, c, "/admin/settings", map[string]string{"shop_name": "Toko Baru"}, nil).AssertRedirect("/admin/settings")
	if v, _ := panel.Setting(ctx, db, "shop_name", "x"); v != "Toko Baru" {
		t.Errorf("shop_name = %q", v)
	}
	if v, _ := panel.Setting(ctx, db, "logo", "x"); v != all["logo"] {
		t.Errorf("the logo was lost: %q", v)
	}
	if v, _ := panel.Setting(ctx, db, "never", "def"); v != "def" {
		t.Errorf("default = %q", v)
	}
	c.Get("/admin/locked").AssertOK().AssertDontSee(">Simpan</button>")
	upload(t, c, "/admin/locked", map[string]string{"secret": "x"}, nil).AssertStatus(http.StatusForbidden)
}
