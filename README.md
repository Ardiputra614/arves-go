# ARVES GO

Framework web Go bergaya Laravel. HTML dirender di server (siap untuk htmx), mudah ditulis, cepat, aman, dan ramah SEO. Perintah CLI: `arves`.

> Status: **tahap 16 (situs dokumentasi, uji layanan asli)**. Fitur di README sudah jalan. Situs dokumentasi: https://ardiputra614.github.io/arves-go/ (aktif setelah GitHub Pages dinyalakan, lihat [Situs dokumentasi](#situs-dokumentasi-dan-uji-layanan-asli-tahap-16)). Lihat [Tahapan](#tahapan).

## Mulai proyek baru

Seperti `laravel new`, proyekmu memakai namamu sendiri. Framework ini hanya jadi dependency di `go.mod`, seperti `laravel/framework` di Composer.

```bash
go install github.com/Ardiputra614/arves-go/cmd/arves@main   # sekali saja
arves new toko                                               # folder toko/, module toko
cd toko
arves serve
```

Buka http://localhost:8080. Butuh Go 1.26 atau lebih baru.

Nama proyek dipakai di folder, `module` di `go.mod`, import di dalam proyek, `APP_NAME` di `.env`, judul halaman dan README. Mau module seperti repo GitHub-mu? `arves new toko --module github.com/kamu/toko`. Pilihan lain: `--api` (backend API saja), `--db postgres`, `--lang id`. Lihat [CLI](#cli-arves-tahap-3).

Hanya ingin melihat contoh tanpa membuat proyek: `git clone https://github.com/Ardiputra614/arves-go && cd arves-go/examples/halo && go run .`

## Contoh kode

```go
cfg, err := config.Load() // baca .env
if err != nil {
    errs.Exit(err)
}
app, err := foundation.New(cfg, foundation.Options{Views: views, Public: public})
if err != nil {
    errs.Exit(err)
}

app.Router.Get("/", func(c *web.Context) error {
    return c.View("home", web.Map{"Title": "Halo"})
}).Name("home")

app.Router.Get("/products/{id}", func(c *web.Context) error {
    return c.JSON(200, web.Map{"id": c.Param("id")})
}).Name("products.show")

errs.Exit(app.Run())
```

## Yang sudah ada di tahap 1

| Bagian | Isi |
|---|---|
| `config` | Baca `.env`, nilai bawaan, validasi saat start (APP_ENV, APP_LANG, APP_TIMEZONE, PORT atau APP_PORT, APP_KEY wajib di production). |
| `router` | Route per method, route bernama, `URL(name, params...)`, group, static file, 404 dan 405 rapi. Nama rute ganda ketahuan saat start, lengkap dengan file dan baris. |
| `web` | `Context`: `Param`, `Query`, `Form`, `View`, `JSON`, `Text`, `Redirect` (hanya ke path lokal, aman dari open redirect), dukungan htmx (`IsHTMX`, `HX-Redirect`). |
| `view` | Layout, komponen, halaman dari `resources/views`. Data otomatis di-escape. Helper `asset` (link berisi versi isi file, `?v=…`, jadi browser langsung mengambil CSS/JS baru setelah deploy), `route`, `rupiah`, `date`, `datetime`, `dict`, `upper`, `lower`; tambah sendiri lewat `foundation.Options{Funcs: template.FuncMap{...}}`. Reload otomatis saat local. |
| `middleware` | Request ID, log per request, header keamanan (CSP, nosniff, HSTS di production), batas ukuran body, CORS. |
| `foundation` | Merakit semuanya, `/health`, timeout server, berhenti dengan rapi saat Ctrl+C. |
| `errs` | Format error 3 baris dengan kode, file dan baris. |

## API JSON

```go
r.Group("/api/v2", func(g *router.Router) {
    g.Use(auth.Bearer(app.DB), auth.Required(""))
    g.Get("/products", h.list).Name("api.products").Returns(200, api.Page[resources.Product]{})
    g.Post("/products", h.store).Name("api.products.store").Describe("Create a product").
        Accepts(requests.StoreProduct{}).Returns(201, resources.Product{})
})
r.Group("/api/v1", func(g *router.Router) {
    g.Use(api.Deprecated(since, sunset, "/api/v2")) // header Deprecation, Sunset, Link
})
```

- **Bentuk JSON:** `arves make:api-resource Product` membuat `app/resources/product.go` dari field model, tanpa field `json:"-"` seperti password. Pakai `api.Map(rows, resources.ProductFrom)` atau `api.NewPage(rows, next, resources.ProductFrom)` untuk daftar dengan cursor.
- **Dokumen OpenAPI:** `arves api:docs` menulis `docs/openapi.json` (OpenAPI 3.1) dari semua rute di bawah `/api`: method, path, parameter, body dan jawaban dari `.Accepts`/`.Returns`, aturan `validate` (required, min, max, email, in), format error problem+json dan keamanan Bearer. Bisa juga disajikan langsung: `r.Get("/api/openapi.json", func(c *web.Context) error { api.Handler(app.Router, api.Info{Title: "Toko API"})(c.Response, c.Request); return nil })`.
- Field `database.Model` keluar sebagai `id`, `created_at`, `updated_at` (dan `deleted_at` untuk soft delete).

## Format error 3 baris

Setiap error ARVES GO maksimal 3 baris, tiap baris maksimal 100 karakter:

```
ARV-ROUTE-001  routes/web.go:9  route name "home" is used twice
Cause: it was already given to routes/web.go:3.
Fix: rename one of them; route names must be unique.
```

Bahasa Inggris bawaan. Pakai `APP_LANG=id` untuk bahasa Indonesia (`Penyebab:` dan `Perbaiki:`). Di halaman error browser, detail ini hanya tampil saat `APP_DEBUG=true`. Di production pengunjung hanya melihat pesan umum, dan detail masuk log.

## Struktur views

```
resources/views/
  layouts/app.html       bingkai halaman, memanggil {{template "content" .}}
  components/card.html   dipakai dengan {{template "components/card" dict "Title" "Halo"}}
  home.html              c.View("home", data)
  products/show.html     c.View("products/show", data)
```

Halaman memakai `layouts/app.html` jika ada. Untuk layout lain, tulis `{{/* layout: admin */}}` di baris pertama halaman, atau `{{/* layout: none */}}` tanpa layout. Field data yang tidak ada langsung jadi error (bukan teks kosong), supaya salah ketik cepat ketahuan.

## Mode API

Isi `APP_API=true` untuk aplikasi backend API saja. Semua error otomatis berupa JSON `application/problem+json` (lengkap dengan `code` dan `request_id`), dan views tidak dipakai. CORS diatur lewat `foundation.Options{CORS: &middleware.CORSOptions{Origins: []string{"https://app.contoh.com"}}}`. Nanti `arves new nama --api` menyiapkan semua ini otomatis.

## Database (tahap 2)

Mendukung PostgreSQL, MySQL, MariaDB, SQLite dan SQL Server (opsional). Driver dipilih sendiri supaya inti tetap kecil:

```go
import _ "modernc.org/sqlite"             // DB_CONNECTION=sqlite
import _ "github.com/jackc/pgx/v5/stdlib"  // DB_CONNECTION=postgres
import _ "github.com/go-sql-driver/mysql"  // DB_CONNECTION=mysql atau mariadb
```

Isi `DB_CONNECTION` dan `DB_DSN` di `.env`, lalu `foundation.New` membuka koneksi `app.DB`. Koneksi lain bisa ditambah dengan `database.Add("laporan", db)`, dan `DB_READ_DSN` memisahkan server baca.

Panel hosting seperti ARVEDEPLOY mengisi databasenya sendiri, dan ARVES GO langsung membacanya kalau `DB_DSN` kosong: `DATABASE_URL` (jenis database dari awalannya, misalnya `postgres://`), atau `DB_CONNECTION` dengan `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, `DB_PASSWORD`. `DB_DSN` selalu menang. Kalau `DATABASE_URL` tidak cocok dengan `DB_CONNECTION`, app berhenti saat start dengan ARV-DB-022.

### Model dan relasi

```go
type Product struct {
    database.Model                       // id, created_at, updated_at
    database.SoftDeletes                 // deleted_at
    Name       string    `db:"name"`
    Price      int64     `db:"price"`
    CategoryID int64     `db:"category_id"`
    Category   *Category `rel:"belongs_to"`
    Tags       []Tag     `rel:"many_to_many,pivot=product_tags"`
    Reviews    []Review  `rel:"has_many,cascade_soft"`
}
```

Nama tabel otomatis jamak dalam snake_case (`Product` jadi `products`), atau tulis method `TableName()`.

### Query

```go
q := database.For[Product](app.DB)

products, err := q.Where("price", ">", 10000).With("Category", "Tags").OrderBy("-price").Get(ctx)
p, err := q.Find(ctx, 12)                  // database.IsNotFound(err) jika tidak ada (404)
page, err := q.Paginate(ctx, 2, 20)         // Items, Total, LastPage
items, next, err := q.CursorPaginate(ctx, 0, 50) // cepat untuk tabel besar
err = q.Chunk(ctx, 1000, func(batch []Product) error { return nil })
```

Hitungan dan perubahan angka langsung di database:

```go
total, err := q.Where("status", "lunas").Sum(ctx, "total")   // juga Avg, Min, Max; tanpa baris hasilnya 0
perStatus, err := q.CountBy(ctx, "status")                   // map: status -> jumlah
n, err := q.Where("id", id).Where("stock", ">", 0).Increment(ctx, "stock", -1) // n == 0: stok habis
taken, err := database.Taken[Product](ctx, app.DB, "slug", in.Slug, p.ID)      // slug dipakai baris lain?
rows, err := app.DB.Query(ctx, "SELECT ... WHERE status = ?", "lunas")         // ? berlaku di semua database
```

`Increment` aman untuk banyak request bersamaan. `Taken` untuk pesan yang ramah; index unik di kolomnya tetap wajib. SQL mentah yang memakai operator `?` milik PostgreSQL ditulis dengan `$1`, bukan `?`.

- Semua nilai dikirim sebagai parameter, dan nama kolom dicek, jadi aman dari SQL injection.
- `With(...)` memuat relasi dengan satu query per relasi, bukan satu per baris. Saat `APP_DEBUG=true`, query yang sama yang berjalan 5 kali atau lebih dalam satu request dicatat sebagai peringatan `ARV-DB-N1`.
- Waktu disimpan dalam UTC dan ditampilkan sesuai `APP_TIMEZONE` lewat helper `date` (5 Agu 2026), `date_long` (5 Agustus 2026) dan `datetime`; nama bulan mengikuti `APP_LANG`.
- Jam milik database (`CURRENT_TIMESTAMP`, trigger, `ON UPDATE`) juga UTC di PostgreSQL, MySQL dan MariaDB. Untuk zona lain, tulis `timezone=` atau `time_zone=` sendiri di `DB_DSN`.

### CRUD banyak data sekaligus

```go
n, err := q.CreateMany(ctx, rows)  // dipecah per batch sesuai batas parameter tiap database, dalam satu transaksi
n, err = q.Where("category_id", 2).Update(ctx, map[string]any{"price": 0}) // update massal
n, err = q.UpdateMany(ctx, map[int64]map[string]any{1: {"price": 1500}, 2: {"price": 2750}}) // nilai beda tiap baris, per ID
n, err = q.Where("stock", 0).Delete(ctx)                                    // hapus massal (soft jika model SoftDeletes)
q.Where("toko", 1).OrWhere("toko", 2).Grouped().Where("id", id)              // (toko = 1 OR toko = 2) AND id = ...
n, err = q.Upsert(ctx, rows, []string{"sku"}, []string{"name", "price"})    // ON CONFLICT / ON DUPLICATE KEY / MERGE (SQL Server)
report, err := database.Bulk(ctx, app.DB, rows, validate, database.BulkOptions{}) // untuk POST /api/v1/products/bulk
```

Jangan menyimpan banyak baris satu per satu di dalam loop: tiap `Update` adalah satu perjalanan ke database, dan bila databasenya jauh dari server, seribu baris bisa memakan beberapa menit. `UpdateMany` mengirimnya sebagai satu perintah per 500 baris dalam satu transaksi.

Untuk model dengan soft delete, `Upsert` di PostgreSQL dan SQLite memakai target `ON CONFLICT (...) WHERE deleted_at IS NULL`, jadi cocok dengan index `UniqueActive` maupun `Unique` biasa. Di SQL Server, `Upsert` memakai `MERGE ... WITH (HOLDLOCK)` dengan syarat yang sama.

### Tahu saat data berubah

`app.DB.OnChange(func(ctx context.Context, c database.Change) { ... })` dipanggil setelah setiap `Create`, `CreateMany`, `Upsert`, `Save`, `Update`, `UpdateMany`, `Delete`, `Restore` dan `ForceDelete`. Di dalam transaksi, ia baru dipanggil setelah commit, dan tidak dipanggil saat rollback. `Change` berisi tabel, aksi (`created`, `saved`, `updated`, `deleted`, `restored`), jumlah baris, dan ID untuk `Create`/`Save`.

`database.Bulk` memvalidasi tiap baris, menyimpan yang valid dalam satu transaksi, dan mengembalikan laporan JSON `{received, saved, failed: [{index, error}]}`. Pakai `AllOrNothing: true` supaya tidak ada yang disimpan jika satu baris gagal.

### Soft delete

`Delete` mengisi `deleted_at`. Data terhapus otomatis disembunyikan dari semua query dan relasi. `WithTrashed()` menampilkan semua, `OnlyTrashed()` hanya yang terhapus, `Restore()` mengembalikan, `ForceDelete()` menghapus permanen. Relasi bertanda `cascade_soft` ikut terhapus dan ikut kembali.

### Transaksi

```go
err := app.DB.Transaction(ctx, func(tx *database.DB) error {
    return database.For[Order](tx).Create(ctx, &order)
}) // commit jika nil, rollback jika error atau panic
```

### Migrasi

```go
migrate.Register("2026_12_19_000001_create_products",
    func(s *migrate.Schema) error {
        return s.Create("products", func(t *migrate.Table) {
            t.ID()
            t.String("sku", 40).Unique()
            t.String("name", 120)
            t.BigInteger("price").Default(0)
            t.ForeignID("category_id").Constrained().OnDelete("cascade")
            t.Timestamps()
            t.SoftDeletes()
        })
    },
    func(s *migrate.Schema) error { return s.Drop("products") })

applied, err := migrate.Up(ctx, app.DB)   // jalankan yang belum
undone, err := migrate.Down(ctx, app.DB, 1) // batalkan batch terakhir
```

Tipe kolom dipetakan per database (misalnya `DateTime` menjadi `TIMESTAMPTZ` di PostgreSQL dan `DATETIME(6)` di MySQL). `ForeignID(...).Constrained()` membuat foreign key sungguhan. `UniqueActive("email")` membuat index unik yang mengabaikan baris terhapus.

Memakai database yang sudah ada? `s.HasTable` membuat migrasi melewati tabel yang sudah ada:

```go
if ok, err := s.HasTable("users"); err != nil || ok {
    return err
}
```

Untuk kolom dan index ada `s.HasColumn("users", "phone")` dan `s.HasIndex("users", "users_email_unique")`.

**Data lama berjam lokal (misalnya WIB).** ARVES GO menyimpan waktu dalam UTC. Pindahkan data lama sekali saja:

```bash
arves time:utc --from=+07:00         # hanya menampilkan: tabel, kolom, contoh sebelum dan sesudah
arves backup:run                     # lalu hentikan app
arves time:utc --from=+07:00 --yes   # ubah semua tabel dalam satu transaksi
```

- Untuk MySQL, MariaDB, PostgreSQL dan SQL Server. Kolom `DATE`, nilai kosong dan tahun sebelum 1901 tidak diubah.
- `TIMESTAMPTZ` dan `DATETIMEOFFSET` sudah menyimpan zona, jadi dilewati kecuali diberi `--include-zoned`.
- `--skip=tabel,tabel.kolom` melewati yang sudah UTC. Tabel buatan framework otomatis dilewati.
- Hanya bisa sekali: tandanya disimpan di tabel `arves_flags`. Jangan dijalankan kalau data sudah pernah diubah dengan cara lain.
- Offset tetap, jadi tidak cocok untuk zona yang punya daylight saving.

### Seeder dan factory

```go
seed.Register("kategori", func(ctx context.Context, db *database.DB) error {
    _, err := database.For[Category](db).CreateMany(ctx, []Category{{Name: "Minuman"}})
    return err
})
products, err := seed.Factory(func(i int) Product {
    return Product{Name: fmt.Sprintf("Produk %d", i), Price: 10000}
}).Count(50).Create(ctx, app.DB)
```

Perintahnya ada di CLI: `arves migrate`, `arves db:seed`, `arves make:model Product -m`.

## CLI `arves` (tahap 3)

```bash
go install github.com/Ardiputra614/arves-go/cmd/arves@main
arves new toko --db sqlite      # atau postgres, mysql, mariadb, sqlserver
cd toko
arves serve                     # http://localhost:8080, restart otomatis saat file berubah
```

`arves new toko --api` membuat proyek backend API saja: tanpa views, `APP_API=true`, rute di `/api/v1`, dan CORS dari `CORS_ORIGINS`.

| Perintah | Fungsi |
|---|---|
| `arves new <nama> [--module path] [--api] [--db ...] [--lang id]` | proyek baru atas namamu (folder, module, `APP_NAME`, README), lengkap dengan `.env`, `APP_KEY`, AGENTS.md. `--module github.com/kamu/toko` memilih path module; bawaannya nama proyek |
| `arves serve` | build, jalankan, dan restart saat `.go`, `.html`, `.css`, `.js` atau `.env` berubah |
| `arves make:controller Product` | `app/controllers/product.go` |
| `arves make:model Product -m` | `app/models/product.go` dan migrasi `create_products` |
| `arves make:migration add_stock_to_products` | file migrasi baru dengan tanggal |
| `arves make:seeder Product` / `make:middleware Auth` | seeder dan middleware |
| `arves migrate`, `migrate:rollback [n]`, `migrate:status` | menjalankan migrasi milik app |
| `arves db:seed [nama...]` | menjalankan seeder |
| `arves route:list` | semua yang dijawab app (termasuk `Static`, `Mount` dan `Stateless`), dengan tanda rute yang butuh login; `--open` hanya yang tidak |
| `arves key:generate` | APP_KEY baru di `.env` |
| `arves make:request`, `make:job`, `make:mail`, `make:notification` | input form dengan aturan, job latar belakang, email, notifikasi |
| `arves make:event`, `make:channel` | event realtime dan aturan siapa yang boleh mendengar channel |
| `arves make:view produk/index`, `make:component`, `make:widget` | halaman, komponen, kartu angka di dasbor ARVES Panel |
| `arves migrate:fresh [--seed]` | hapus semua tabel lalu migrasi ulang; ditolak di production kecuali `--force` |
| `arves time:utc --from=+07:00 [--yes]` | pindahkan waktu data lama ke UTC, sekali saja |
| `arves model:prune` | hapus permanen data soft delete yang lebih tua dari `database.Prunable[T](hari)` |
| `arves queue:failed`, `queue:retry <id...\|all>` | lihat dan ulangi job yang gagal |
| `arves schedule:list`, `schedule:run` | daftar jadwal dengan waktu berikutnya; jalankan yang jatuh tempo (untuk cron sistem) |
| `arves backup:verify <file>`, `backup:clean [--keep=14]` | cek backup utuh dan jenisnya benar; hapus backup lama |
| `arves log:tail [-n 50] [--no-follow]` | log terbaru dengan warna (`LOG_CHANNEL=daily` menulis `storage/logs/arves-TANGGAL.log`, disimpan `LOG_DAYS` hari) |
| `arves explain ARV-DB-004 [--id]` | arti kode error dan cara memperbaikinya; tanpa kode menampilkan semua kode |
| `arves key:rotate` | APP_KEY baru, yang lama dipindah ke `APP_PREVIOUS_KEYS` supaya data lama tetap terbaca |
| `arves test [paket]` | `go test` dengan database SQLite sementara, tidak menyentuh database di `.env` |
| `arves doctor --fix`, `arves file:restore AGENTS.md [--force]` | buat ulang file bawaan yang terhapus; `--force` menyimpan yang lama sebagai `.bak` |
| `arves agents:update` | perbarui bagian bawaan AGENTS.md dan daftar `docs/`, catatanmu di bawahnya tidak diubah |
| `arves upgrade [--to=vX]` | naik ke ARVES GO terbaru, ubah kode lama yang dikenalnya (misalnya `routes.Web(app)`), lalu cek build |

Perintah lain yang tidak dikenal CLI diteruskan ke app, termasuk perintah buatanmu lewat `app.Command`.

Perintah database dan rute dijalankan lewat app itu sendiri (`go run . migrate`), jadi migrasi dan seeder yang dipakai selalu milik proyek. Di kode app, `errs.Exit(app.Start())` menjalankan server atau perintah tersebut. `make:*` tidak pernah menimpa file yang sudah ada.

Proyek baru mengambil framework dari branch `main` (atau versi di `ARVES_VERSION`). Untuk mengembangkan framework secara lokal: `arves new toko --framework ../arves-go`.

## Pindah halaman tanpa muat ulang

Tambahkan `{{arves_navigate}}` di `<head>` layout dan halaman terasa seperti aplikasi: klik link dan form `GET` berpindah tanpa muat ulang, dengan garis loading dan perpindahan halus. Server tetap mengirim HTML lengkap (SEO tidak berubah), dan form `POST`, link luar serta halaman berlayout lain tetap dimuat penuh. Detail: [docs/navigasi.md](docs/navigasi.md).

## Form dan keamanan (tahap 4)

### Validasi

```go
type ProductForm struct {
    Name  string `form:"name"  validate:"required,max=120"`
    Price int64  `form:"price" validate:"min=0"`
    Email string `form:"email" validate:"omitempty,email"`
}

func (ProductController) Store(c *web.Context) error {
    var f ProductForm
    if err := c.Validate(&f); err != nil {
        return err // browser: kembali ke form dengan error dan isian lama; JSON: 422 dengan daftar error
    }
    c.Session().Flash("status", "Produk disimpan")
    return c.RedirectRoute("products.index")
}
```

Aturan: `required`, `omitempty`, `min`, `max`, `len`, `maxbytes`, `email`, `url`, `in=a|b`, `numeric`, `alpha`, `alphanum`, `uuid`, `date`, `confirmed`. Untuk aturan khusus, tulis method `Check(e validate.Errors)` di struct. Pesan mengikuti `APP_LANG`. Angka seperti `125.000` dibaca sebagai 125000.

**Field yang diisi.** `c.Bind` dan `c.Validate` hanya mengisi field yang punya nama di tag `form` atau `json`, sama untuk formulir dan JSON, termasuk objek di dalam objek dan di dalam daftar. Yang tidak pernah diisi dari request: field tanpa tag, `form:"-"`, `database.Model`, `SoftDeletes`, `BelongsToTenant`, serta field dengan `db:"id"`, `db:"tenant_id"`, `db:"created_at"`, `db:"updated_at"` dan `db:"deleted_at"`. Butuh id dari request? Tulis di struct input sendiri, tanpa tag `db`. Tetap pakai struct khusus untuk input, bukan model: tag `json` di model yang dibuat untuk jawaban API juga membuka field itu untuk diisi.

Di view:

```html
<form method="post" action="{{route "products.store"}}">
  {{csrf_field .}}
  <input name="name" value="{{old . "name"}}">
  <small>{{error . "name"}}</small>
</form>
{{with flash . "status"}}<p>{{.}}</p>{{end}}
```

### Sesi, CSRF dan flash

Saat bukan mode API, setiap request punya sesi di cookie terenkripsi (HttpOnly, SameSite=Lax, Secure di production). `c.Session().Put/Get/Forget/Flash`, dan `Regenerate()` saat login atau logout. POST, PUT, PATCH dan DELETE wajib membawa token CSRF lewat `{{csrf_field .}}` atau header `X-CSRF-Token` (untuk htmx, ambil dari `<meta name="csrf-token">`). Tanpa token, jawabannya 419. Klien API yang memakai header `Authorization: Bearer ...` tanpa cookie sesi tidak butuh token CSRF, karena browser tidak pernah menambah header itu sendiri. Browser yang punya cookie sesi tetap wajib membawa token walau ada header Bearer.

**Halaman publik bisa di-cache.** Pengunjung baru baru diberi cookie kalau memang perlu: ada yang disimpan atau di-flash, token CSRF ditulis ke halaman, atau handler memanggil `c.Session()`. Untuk halaman tanpa form POST, kirim `"Public": true` supaya layout bawaan tidak menulis `<meta name="csrf-token">`:

```go
c.SetHeader("Cache-Control", "public, max-age=300")
return c.View("home", web.Map{"Title": "Toko", "Public": true})
```

Kalau respons itu ternyata membawa cookie atau token, framework mengubahnya jadi `private` supaya tidak tersimpan di cache bersama. Untuk sekadar membaca sesi tanpa membuat cookie, pakai `web.PeekSession(c.Context())`. Jangan cache bersama halaman yang isinya berbeda per pengguna (nama, keranjang).

### Webhook dan API publik

Webhook dan API yang dipanggil server lain tidak punya token CSRF. Daftarkan lewat `app.Stateless`: tanpa sesi, tanpa cookie, tanpa cek CSRF, tetapi tetap dengan log, header keamanan, batas body dan IP asli pengunjung.

```go
app.Stateless(foundation.StatelessOptions{InMaintenance: true}, func(g *router.Router) {
    g.Post("/webhook/pembayaran", hooks.Payment).Name("webhook.payment")
})
```

- Pemeriksaan pengirim tetap tugasmu: tanda tangan untuk webhook, `auth.Bearer` untuk API.
- `InMaintenance: true` membuat rute tetap jalan saat `arves down`, supaya pemberitahuan pembayaran tidak hilang.
- API yang juga dipanggil halaman sendiri di alamat yang sama: isi `Only: web.NoSession`. Browser yang membawa cookie sesi masuk ke rute biasa dan tetap dicek CSRF.

### Lainnya

- **HTML dari editor:** `htmlclean.Policy{Site: app.Config.URL}.HTML(post.Body)` menyisakan tag dan atribut di daftar izin saja; script, style, iframe, form dan SVG dibuang. `htmlclean.Text(post.Body, 160)` untuk cuplikan. Simpan isi aslinya, bersihkan saat ditampilkan.
- **CSP per grup:** `g.Use(middleware.AllowCSP("img-src https:"))` menambah izin untuk sebagian halaman saja.
- **Aturan `slug`:** hanya huruf kecil, angka dan tanda hubung.
- **Rate limit:** `r.Use(middleware.RateLimit(5, time.Minute, nil))`, jawab 429 dengan `Retry-After`. Disimpan di memori per server, IPv6 dihitung per /64.
- **Upload aman:** `name, err := c.SaveUpload("photo", "storage/uploads", web.UploadRules{Types: []string{"image/png", "image/jpeg"}})` mengecek isi file asli, ukuran, dan memberi nama acak.
- **Gambar ringan:** `out, ok, err := picture.Shrink(data, picture.Options{MaxWidth: 800, MaxHeight: 800})` memperkecil JPG, PNG atau WEBP ke dalam kotak itu (tidak pernah diperbesar), menegakkan foto kamera, lalu menyimpannya sebagai WebP (kualitas bawaan 82, transparansi tetap). `ok` false berarti simpan yang asli (GIF, animasi, SVG, atau hasilnya tidak lebih kecil). Gambar di atas 40 megapiksel ditolak. Murni Go, jadi app tetap satu berkas statis (`CGO_ENABLED=0`).
- **Enkripsi kolom:** `` Phone secure.Encrypted `db:"phone"` `` disimpan terenkripsi AES-256-GCM dengan `APP_KEY`.
- **Link bertanda tangan:** `app.Keys.SignURL("/invoices/7/download", 24*time.Hour)` dan middleware `app.Signed`.
- **Rotasi kunci:** pindahkan kunci lama ke `APP_PREVIOUS_KEYS`; data dan link lama tetap terbaca.
- **Panggil URL dari pengguna:** `safehttp.Get(ctx, url)` menolak alamat privat, loopback dan metadata cloud (SSRF) dan membatasi jawaban 10 MB. Gateway internal yang memang perlu: `safehttp.Options{AllowHosts: []string{"n8n.internal:5678"}}`.
- **Tes serangan:** folder `security/` mencoba XSS, CSRF, SQL injection, open redirect, cookie palsu, mass assignment, path traversal, upload palsu, SSRF, link palsu dan brute force.

## Auth dan layanan (tahap 5)

### Auth

`arves make:auth` membuat tabel users, api_tokens dan user_sessions, model `User`, `AuthController` (daftar, masuk, keluar, verifikasi email) dan halaman login, register serta verifikasi, lalu mencetak rute yang perlu ditambahkan.

Juga ada lupa password (link 1 jam yang mati setelah dipakai karena terikat ke password lama, jawaban sama untuk email terdaftar atau tidak), kotak "ingat saya" (sesi 30 hari, `auth.Remember`), dan halaman konfirmasi password untuk langkah penting (`auth.PasswordConfirmed`).

Setelah daftar, pengguna menerima email berisi link bertanda tangan yang berlaku 1 jam (`auth.VerifyURL`). Link berhenti berlaku jika email diganti. Halaman yang butuh email terverifikasi dijaga dengan `auth.Verified("/email/verify", a.IsVerified)`. Saat bukan production dan `MAIL_DRIVER=log`, isi email (termasuk link) tampil di log supaya bisa dicoba.

```go
auth.Login(c, user.ID)              // juga memperbarui sesi (anti session fixation)
auth.Logout(c)
auth.ID(c)                          // 0 jika tamu
r.Use(auth.Required("/login"))      // tamu dialihkan ke /login, klien API dapat 401
r.Use(auth.Guest("/"))              // halaman login hanya untuk tamu
```

- **Password:** `auth.Hash` dan `auth.Check` (bcrypt). Pesan login salah sama untuk email dan password, dan `auth.DummyHash` membuat waktunya sama. Untuk password baru pakai aturan `maxbytes=72` (batas bcrypt), supaya password yang terlalu panjang mendapat pesan, bukan halaman error.
- **Batas tebakan password per akun:** `auth.NewGuard(auth.GuardOptions{})`, dipakai otomatis oleh `make:auth`. Rate limit per IP tidak cukup kalau penebak memakai banyak alamat. Bawaannya, untuk satu akun: 5 password salah per jaringan dan 50 dari semua jaringan, per 15 menit. Orang lain tidak bisa mengunci pemilik akun: jaringan yang sudah berhenti tidak lagi menambah hitungan akun, browser yang pernah berhasil masuk punya hitungan sendiri (cookie `arves_known`), dan reset password lewat email langsung membuka jalan masuk. Banyak server? Isi `Store: middleware.RedisRateStore(...)`.

```go
var guard = auth.NewGuard(auth.GuardOptions{})

if wait := guard.Allow(c, f.Email); wait > 0 { // sebelum memeriksa password
    e := validate.Errors{}
    e.Add("email", auth.TooManyTries(wait))
    return e
}
// ... periksa password ...
guard.Passed(c, f.Email)
auth.Login(c, u.ID)
```

  Untuk halaman konfirmasi password pengguna yang sudah masuk, pakai `guard.AllowUser(c)` dan `guard.PassedUser(c)`.
- **Pengguna nonaktif:** `g.Use(auth.Active("/login", func(c *web.Context) (bool, error) { ... }))` mengeluarkan pengguna yang diblokir atau dihapus di request berikutnya, tanpa menunggu sesinya habis.
- **Email di belakang layar:** `app.MailLater(ctx, mail.Message{...})` mengirim lewat antrean, jadi pengunjung tidak menunggu dan lama jawaban tidak membocorkan email mana yang terdaftar. Isi email dienkripsi di antrean. Dengan `QUEUE_DRIVER=database`, jalankan `arves queue:work`. Di `APP_ENV=testing` email langsung dikirim supaya mudah dites.
- **Token API:** `plain, err := auth.IssueToken(ctx, db, userID, "hp", 30*24*time.Hour)`; hanya hash SHA-256 yang disimpan. Pasang `auth.Bearer(db)` dan `auth.Required("")` di rute API. Saat password diganti, panggil `auth.RevokeTokens(ctx, db, userID)` supaya token lama ikut mati (`make:auth` sudah melakukannya di reset password, termasuk mengeluarkan semua perangkat). Beri umur pada token; `API_TOKEN_MAX_DAYS` (90 di app baru) menolak token yang lebih tua, juga yang dibuat tanpa kedaluwarsa. Lihat [standar API](docs/keamanan.md#standar-api).
- **Izin:** `auth.Define("product.update", rule)`, lalu `auth.Authorize(c, "product.update", product)` (403 jika tidak boleh). Izin yang tidak terdaftar selalu ditolak.
- **2FA siap pakai:** `auth.RegisterTwoFactorMigrations()` membuat tabel `user_two_factors` (tabel users tidak berubah). Menyalakan: `auth.SetupTwoFactor` (secret untuk QR), lalu `auth.EnableTwoFactor(ctx, db, id, kode)` yang memberi 8 kode cadangan. Saat login, setelah password benar:

```go
if on, err := auth.TwoFactorOn(ctx, db, u.ID); err != nil {
    return err
} else if on {
    auth.BeginTwoFactor(c, u.ID, 0) // belum masuk: auth.ID(c) tetap 0
    return c.Redirect("/login/kode")
}
auth.Login(c, u.ID)

// di halaman kode
id, ok := auth.PendingTwoFactor(c)                       // !ok: kembali ke /login
ok, err := auth.CheckTwoFactor(ctx, app.DB, id, f.Kode)  // kode aplikasi atau kode cadangan
if ok { auth.FinishTwoFactor(c) }
```

  Setiap kode hanya berlaku sekali. Setelah 5 kode salah berturut-turut, `CheckTwoFactor` mengembalikan `auth.ErrTwoFactorPaused` selama 15 menit untuk pengguna itu. `auth.DisableTwoFactor` mematikannya (minta password dulu).
- **2FA dengan penyimpanan sendiri:** `auth.NewTOTPSecret`, `auth.TOTPURL` untuk QR. Untuk login pakai `step, ok := auth.VerifyTOTPStep(secret, kode, u.TOTPLastStep)` lalu simpan `step` (kolom BIGINT, mulai 0), sehingga kode yang sudah dipakai tidak bisa dipakai lagi. `auth.VerifyTOTP` tetap ada untuk cek sekali tanpa riwayat. Simpan secret di kolom `secure.Encrypted`.

### Keamanan akun lainnya

- **Perangkat yang sedang login:** dicatat otomatis di tabel `user_sessions` untuk semua app dengan database (jalankan `arves migrate`), jadi salinan cookie mati setelah logout. Pakai `auth.Devices(c, db)`, `auth.LogoutOthers(c, db)` (misalnya setelah ganti password), `auth.LogoutDevice` dan `auth.LogoutEverywhere`. Sesi yang barisnya dihapus langsung keluar di request berikutnya.
- **Kode cadangan 2FA:** `plain, hashes := auth.RecoveryCodes(8)`; tampilkan `plain` sekali, simpan `hashes`. `auth.UseRecoveryCode(hashes, kode)` mengembalikan sisa hash; satu kode hanya berlaku sekali.
- **Login Google dan GitHub:** paket `oauth` (alur authorization code dengan PKCE dan state sekali pakai):

```go
google := oauth.Google(os.Getenv("GOOGLE_CLIENT_ID"), os.Getenv("GOOGLE_CLIENT_SECRET"), app.Config.URL+"/auth/google/callback")
r.Get("/auth/google", google.Redirect)
r.Get("/auth/google/callback", func(c *web.Context) error {
    u, err := google.Callback(c) // u.Provider, u.ID, u.Email, u.EmailVerified, u.Name, u.Avatar
    ...
})
```

Cocokkan akun lewat `u.Provider` + `u.ID`. Hubungkan ke akun lama lewat email hanya jika `u.EmailVerified`. `oauth.GitHub` mengambil email utama yang sudah terverifikasi. Provider lain: isi `oauth.Provider` sendiri; `TokenURL` dan `UserURL` wajib https dan berhost sama dengan `AuthURL`, atau daftarkan di `AllowHosts`. Redirect dari provider tidak diikuti.

### Layanan bawaan di `app`

| Layanan | Pakai |
|---|---|
| `app.Cache` | `cache.Remember(ctx, app.Cache, "kunci", 5*time.Minute, fn)`. Cache memori dibatasi 100.000 kunci dan 64 MB (atur `MaxItems`, `MaxBytes`), tanpa goroutine, dan menyimpan salinan nilai |
| `app.Mailer` | `app.Mailer.Send(ctx, mail.Message{To: ..., Subject: ..., HTML: ..., Text: ...})`; SMTP dengan STARTTLS, atau dicatat di log saat coding |
| `app.Queue` | `queue.Register("nama", handler)` lalu `app.Queue.Push(ctx, "nama", data, 0)`; driver memory atau database (`queue.RegisterMigrations()`, `arves queue:work`), retry dengan jeda bertambah, gagal masuk `failed_jobs`. Job dijamin jalan minimal sekali, jadi buat handler aman dijalankan ulang (misal cek dulu apakah email sudah terkirim) |
| `app.Schedule` | `app.Schedule.Call("laporan", fn).DailyAt("07:00")`, `.Hourly()`, `.Cron("*/15 * * * *")`; jalankan `arves schedule:work`; tidak dobel jika run sebelumnya belum selesai. Banyak server: `app.Schedule.UseLock(schedule.DatabaseLock{DB: app.DB})` (tambah `schedule.RegisterMigrations()`) atau `schedule.RedisLock`, lalu `.OnOneServer()` di task yang cukup jalan di satu server; `.LockFor(2*time.Hour)` untuk task yang lama |
| `app.Hub` | realtime lewat Server-Sent Events (`app.Hub.Handler(allow)`, cocok dengan ekstensi sse htmx) atau WebSocket (`app.Hub.WebSocket(allow, realtime.WSOptions{})`, tanpa library luar, hanya menerima halaman dari situs sendiri kecuali `Origins` diisi, bisa menerima pesan lewat `OnMessage`, koneksi yang diam lebih dari `IdleTimeout` (bawaan 70 detik) ditutup). Stream dibatasi per client (`MaxPerClient`, 100) dan per server (`MaxConnections`, 10.000); channel `tenant.<id>.*` hanya untuk tenant itu. Kirim manual dengan `app.Hub.Publish("orders", "created", order)`, atau otomatis setiap data berubah dengan `app.Hub.BroadcastChanges(app.DB, "orders")` |

### Lainnya

- **Situs publik:** `app.Wrap(middleware.Compress, middleware.OneHost(app.Config.URL), middleware.TrimSlash())` untuk gzip, mengarahkan `www` ke satu alamat, dan membuang garis miring akhir. Pengalihannya tidak pernah keluar dari situs. Lepas `Compress` kalau proxy di depan sudah mengompres.
- **Berkas di akar situs:** `r.File("/favicon.ico", public, "favicon.ico")`. Upload untuk pengunjung: `r.Mount("/uploads", http.StripPrefix("/uploads", storage.Local{Root: "storage/uploads"}.Public()))`; gambar, video, audio dan PDF dibuka di browser, selain itu (termasuk SVG dan HTML) selalu diunduh.
- **Data terstruktur dan RSS:** `seo.JSONLD(map[string]any{"@type": "Product", ...})`, `seo.Breadcrumbs(...)`, `seo.RSS(...)`, dan `seo.Slug("Kopi Susu")`.
- **Hapus cache per kelompok:** `produk := cache.NewGroup(app.Cache, "produk")`, pakai seperti cache biasa, lalu `produk.Flush(ctx)` setelah data berubah. Dengan Redis berlaku untuk semua server.
- **Jadwal di proses web:** `app.ScheduleInWeb = true` atau `SCHEDULE_IN_WEB=true`, tanpa `arves schedule:work` terpisah. Banyak server: tetap pakai `Schedule.UseLock` dan `.OnOneServer()`.
- **Saat server berhenti:** `app.OnStop(fn)` jalan setelah request dan jadwal terakhir selesai, sebelum database ditutup (paling lama 30 detik).
- **Password lewat perintah:** `foundation.AskPassword("Password admin", "ADMIN_PASSWORD")` bertanya dua kali tanpa menampilkannya, atau membaca environment.
- **SEO:** `web.Map{"SEO": seo.Meta{Title, Description, Canonical, Image}}` dan `{{seo_tags .}}` di layout; `seo.Sitemap(...)` dan `seo.Robots(...)` (robots menolak semua crawler di luar production).
- **Penyimpanan file:** `storage.Local{Root: "storage/app", BaseURL: "/files"}` dengan `Put`, `Open`, `Delete`, `URL`; nama yang keluar folder ditolak, termasuk lewat symlink di dalam folder (memakai `os.Root`). File ditulis lengkap dulu baru dipindah, izinnya 0640, dan `URL` meng-escape nama.
- **Notifikasi:** `notify.Send(ctx, msg, notify.Mail(app.Mailer), notify.Database(app.DB))`, daftar belum dibaca dengan `notify.Unread`.
- **Backup:** `arves backup:run`, `backup:list`, `backup:restore <file>`. SQLite memakai `VACUUM INTO`; PostgreSQL dan MySQL memakai `pg_dump` dan `mysqldump` (password lewat environment, tidak terlihat di daftar proses). Simpan 14 file terbaru. Jadwalkan dengan `app.Schedule`.
- **Mode maintenance:** `arves down rahasia` lalu `arves up`. Pengunjung dapat 503, kecuali yang membuka `/?secret=rahasia`. `/health`, `/healthz`, dan `/livez` tetap menjawab 200.
- **Terjemahan:** file `lang/en.json` dan `lang/id.json` lewat `foundation.Options{Lang: ...}`, lalu `{{t "welcome" .Name}}`.
- **Log:** teks saat coding, JSON di production. Error 5xx mencatat penyebab aslinya.
- **Perintah sendiri:** `app.Command("laporan:kirim", fn)` lalu `go run . laporan:kirim`.


## Alat, tes dan deploy (tahap 6)

| Perintah | Fungsi |
|---|---|
| `arves check` | sebelum production: `.env` (APP_DEBUG, APP_KEY, `.env` ikut git), `go vet`, `gofmt`, `govulncheck`, `gosec` jika terpasang, dan pola kode berisiko (SQL digabung dari teks, `template.HTML`, open redirect, TLS dimatikan, rahasia di kode). Keluar dengan error jika ada baris ERROR. Tambah `// arves:ignore` di baris yang memang aman. |
| `arves check --install-hook` | menjalankan `arves check` sebelum setiap `git push` |
| `arves doctor` | cek versi Go, `.env`, APP_KEY, govulncheck dan npm |
| `arves build` | binary production kecil di `bin/app` (dan `npm run build` jika ada frontend) |
| `arves context` | menulis `docs/ai/context.md`: rute, model dan kolomnya, migrasi dan view, supaya agen AI hemat token |
| `arves make:doc prd` / `design` | template opsional `docs/PRD.md` dan `docs/DESIGN.md` |
| `arves install react` / `vue` | frontend opsional dengan Vite dalam mode island; pakai `{{vite "frontend/main.js"}}` di layout dan `<div data-island="Counter">` di view |

Proyek baru juga mendapat `CLAUDE.md`, `docs/ai/`, `Dockerfile`, `.dockerignore` dan workflow GitHub Actions.

### Menguji app

```go
func TestProduk(t *testing.T) {
    c := arvestest.New(t, app.Handler())
    c.Get("/produk/baru").AssertOK().AssertSee("Tambah produk")
    c.Post("/produk", arvestest.Form{"name": "Kopi"}).AssertRedirect("/produk") // token CSRF otomatis
    c.Get("/produk").AssertSee("Kopi")
}
```

`arvestest.RefreshDatabase(t, db)` menjalankan semua migrasi sebelum tes dan membatalkannya sesudahnya.

### CI framework

Workflow `.github/workflows/ci.yml` menjalankan: tes dengan race detector, target ukuran binary di bawah 20 MB, tes database di PostgreSQL, MySQL, MariaDB dan SQL Server 2022, pengecekan ARVES Panel di Chrome sungguhan (desktop dan HP, terang dan gelap, dengan screenshot sebagai artifact), `govulncheck`, `gosec` (semua aturan untuk kode framework; untuk CLI `arves` aturan G702/G703 dilewati karena CLI memang menulis file dan menjalankan `go` dari argumen pengembang sendiri), fuzzing singkat, pindaian OWASP ZAP pada contoh app, pemindaian rahasia (gitleaks) pada seluruh riwayat, pemeriksaan dependensi di setiap pull request, dan CodeQL. Rinciannya di [docs/keamanan.md](docs/keamanan.md#ci-dan-rantai-pasok). Tes database bisa dijalankan sendiri:

```bash
ARVES_TEST_DB=postgres ARVES_TEST_DSN='postgres://postgres:postgres@127.0.0.1:5432/arves?sslmode=disable' go test ./database
```

### Deploy

Lihat [docs/deploy.md](docs/deploy.md): build, pengaturan server, ARVEDEPLOY, Docker, dan reverse proxy.

## Paket dan ARVES Panel (tahap 7)

### ARVES Panel

Panel admin modern seperti Filament: sidebar yang bisa diciutkan, kartu membulat dengan bayangan halus, mode gelap dan terang, empat warna aksen (indigo, blue, teal, rose), ikon garis, tabel lega dengan aksi di menu, command palette (Ctrl+K), notifikasi toast, dan tampilan penuh di HP. CSS dan JS-nya ikut di dalam binary, jadi tidak ada request ke luar (cocok dengan CSP bawaan).

```bash
arves make:auth            # panel butuh login
arves install panel        # membuat app/panel/panel.go dan PANEL_ADMIN_IDS=1 di .env
arves make:resource Product
arves migrate
```

`make:resource` membaca field model dan menebak kolom serta form (teks, email, angka, rupiah, tanggal, toggle). Hasilnya bisa diubah:

```go
panel.Add(p, panel.Resource[models.Product]{
    Label: "Produk", Icon: "package",
    Table:   []*panel.Column{panel.Text("name").Label("Nama").Searchable().Sortable(), panel.Money("price").Sortable(), panel.Badge("status")},
    Filters: []*panel.Filter{panel.SelectFilter("status", "aktif", "draf")},
    Form:    []*panel.Field{panel.TextInput("name").Required().Max(120), panel.MoneyInput("price").Required().Min(0), panel.Select("status", "aktif", "draf")},
})
p.AddStat(panel.Stat{Label: "Produk", Icon: "package", Value: countProducts})
p.AddChart(panel.Chart{Label: "Penjualan 7 hari", Data: salesByDay})
```

- **Upload file:** `panel.ImageInput("photo").Dir("products")` dan `panel.FileInput("brief")` (gambar dan PDF; atur `Types` dan `MaxSize`, bawaan 2 MB). Kolomnya menyimpan nama file acak. Bawaannya file disimpan privat di `storage/uploads` dan hanya bisa dibuka pengguna panel. Untuk file yang dilihat pengunjung, isi `panel.Config{Disk: storage.Local{Root: "public/uploads", BaseURL: "/uploads"}}` atau disk S3. File lama tidak dihapus saat diganti, kecuali kolomnya memakai `.DeleteOld()`.
- **Halaman pengaturan:** `p.AddSettings(panel.Settings{Form: ...})` sebelum `Mount`, lalu baca nilainya dengan `panel.Setting(ctx, app.DB, "shop_name", "Toko")` atau `panel.AllSettings`. Butuh `panel.RegisterMigrations()` dan `arves migrate` (tabel `panel_settings`). Aturannya `settings.view` dan `settings.update`.
- **Isian siap pakai:** `panel.SlugInput("slug", "title").Unique()` (kosong berarti dibuat dari judul), `panel.URLInput`, `.Default("aktif")`, `.DefaultFrom(fn)`, `.Rows(12)`, `.Section("Kontak")`, dan `.Rule(fn)` untuk aturan sendiri.
- **Aturan per data:** `Check` memeriksa seluruh isian sebelum disimpan, `CanDelete` menolak hapus dengan `panel.Refuse("masih punya 3 artikel")`, `OrderBy` urutan awal daftar, `ViewURL` link ke halaman publiknya, `.Format(fn)` mengubah teks kolom, dan `panel.Computed("Produk", fn)` menambah kolom hitungan dengan satu kueri per halaman.
- **Halaman akun:** `panel.Config{Account: &panel.Account{Find: ..., SavePassword: ..., QR: ...}}` menambah ganti password dan verifikasi dua langkah. Password salah di halaman ini dibatasi 5 kali per 15 menit untuk setiap pengguna; untuk beberapa server, isi `Account.Guard` dengan `Store` bersama. Dasbor mengingatkan admin yang belum menyalakannya. Butuh `auth.RegisterTwoFactorMigrations()`.
- **Terhubung ke web:** `Changed` jalan setelah setiap perubahan (misalnya mengosongkan cache halaman publik), `Notices` menampilkan pengingat di dasbor, `LogoutPath` alamat tombol Keluar, dan `p.MountOn(r)` memasang panel di grup yang sudah memakai `auth.Track`. Pengaturan bisa disimpan di tabel sendiri lewat `Settings.Load` dan `Settings.Store`.
- **Halaman sendiri di menu:** `p.AddLink(panel.Link{Label: "Transaksi", Href: "/admin/transaksi", Icon: "receipt"})` menaruh halaman buatanmu di menu, urut dengan data lain. `Config.Home` memakai dasbor buatanmu, dan `p.Menu(c)` memberi menu yang sama untuk layout halaman itu. Grup rute `/admin` milikmu boleh ada di samping panel; middleware-nya tidak tercampur.
- **Tampilan sendiri:** `panel.Config{Views: folder, Data: fn}` mengganti halaman panel dengan file milik app, supaya panel terlihat sama dengan admin lainnya. File `layouts/app.html` di `folder` menggantikan layout bawaan (isi halaman tetap `{{template "content" .}}`, menu di `.Nav`, token di `.CSRF`, data dari `Data` di `.App`). `<html data-theme="light">` mengunci tema. Muat `panel.css` dari `{{path}}/assets/panel.css`, dan `panel.js` untuk menu aksi, pilih banyak dan konfirmasi hapus.
- **Angka dan tanggal:** rupiah boleh ditulis `125.000` atau `1.250,50`, desimal `2,5` atau `2.5`. `panel.DateInput("valid_from").Local()` berarti tengah malam di `APP_TIMEZONE`, untuk kolom yang dibandingkan dengan jam.
- **Pilihan dari tabel:** `panel.Select("category_id").OptionsFrom(loadCategories)` memuat pilihan setiap form dibuka, jadi kategori baru langsung muncul.
- **Daftar:** cari, filter, urutkan, halaman, pilih banyak lalu hapus, ekspor CSV yang dibaca per 500 baris (aman dari formula injection).
- **Soft delete:** filter Terhapus (tanpa, dengan, hanya), Pulihkan, dan Hapus permanen.
- **Izin:** hanya pengguna di `PANEL_ADMIN_IDS` (aturan `panel.access`). Aturan per resource: `products.view`, `products.create`, `products.update` dan `products.delete`. Aksi tanpa aturan terbuka untuk semua pengguna panel, dan log menyebut daftarnya sekali supaya salah ketik nama aturan ketahuan. Kalau hak pengguna panel berbeda-beda, pakai `panel.Config{Strict: true}`: aksi tanpa aturan ditolak.
- **Batas data:** `Resource.Scope` membatasi data yang tampil dan semua aksinya (ubah, hapus, hapus banyak, pulihkan, hapus permanen). Data di luar batas dijawab 404.
- **Log aktivitas:** tambah, ubah, hapus dan pulihkan tercatat di `panel_activities` dan tampil di dasbor.

### Paket

| Perintah | Fungsi |
|---|---|
| `arves install telegram`, `arves install whatsapp` | paket resmi saluran notifikasi, dipakai dengan `notify.Via("telegram")` |
| `arves install fcm` | paket resmi notifikasi push ke HP lewat Firebase Cloud Messaging |
| `arves install wagateway` | paket resmi WhatsApp lewat wa-gateway sendiri: `notify.Via("wagateway")`, status, QR dan antrean |
| `arves install payment` | paket resmi pembayaran Tripay, Midtrans, iPaymu dan AidiPay dengan satu cara pakai dan webhook yang selalu mengecek ulang ke gateway ([contoh](packages/README.md#pembayaran)) |
| `arves install panel` | paket resmi ARVES Panel |
| `arves install github.com/kamu/paket [--yes]` | paket pihak ketiga; sumber yang belum dikenal harus dikonfirmasi dengan `--yes` setelah membaca kodenya |
| `arves remove <paket>` | melepas paket dari app |
| `arves make:package github.com/kamu/arves-hello` | kerangka paket baru (`go.mod`, `register.go`, `arves-package.json`) |

Paket dipasang lewat `app/providers/providers.go`: setiap paket punya fungsi `Register(app)` yang bisa menambah rute, middleware, perintah atau jadwal. `arves-package.json` berisi nama, deskripsi, variabel `.env` yang dibutuhkan, dan catatan setelah dipasang.

## Contoh nyata (tahap 8)

[examples/katalog](examples/katalog) adalah app katalog produk lengkap yang memakai hampir semua fitur: halaman publik dengan pencarian, filter kategori, halaman produk, sitemap dan robots untuk SEO, login admin dengan rate limit, ARVES Panel (dasbor, statistik, grafik, produk dengan soft delete, kategori), API JSON dengan cursor dan simpan massal lewat token, update realtime otomatis (SSE dan WebSocket), cache, backup harian dan tugas terjadwal.

```bash
cd examples/katalog
go run . migrate && go run . db:seed
go run .   # http://localhost:8080, admin di /admin
```

## Tailwind CSS tanpa Node (tahap 13)

Proyek web baru memakai Tailwind CSS v4 secara bawaan, tanpa Node dan npm. `arves` mengunduh binary resmi Tailwind sekali ke `~/.arves/bin`, lalu mencocokkan checksum SHA-256 yang dikunci di CLI. Kalau checksum tidak cocok, file ditolak.

- `arves serve` menjalankan Tailwind dalam mode watch, jadi `public/app.css` ikut berubah saat kamu menyimpan view.
- `arves build` membuat CSS yang sudah dikecilkan sebelum build Go.
- Sumbernya `resources/css/app.css`. Kelas bawaan (`.bar`, `.wrap`, `.card`, `.btn`) tetap ada di sana, jadi view lama tidak rusak.
- `arves new toko --no-tailwind` memakai CSS biasa saja.
- `arves install tailwind` menambahkan Tailwind ke proyek lama.
- `ARVES_TAILWIND=/jalur/ke/tailwindcss` memakai binary milikmu sendiri, misalnya di server tanpa internet.

## Realtime, notifikasi chat dan S3 (tahap 14)

**Channel privat dan presence.** Channel `private-*` dan `presence-*` selalu ditolak kalau tidak ada fungsi izin, jadi tidak bisa terbuka tanpa sengaja.

```go
allow := realtime.Channels{
    "orders":             realtime.Public,
    "private-user.{id}":  func(c *web.Context, p map[string]string) bool { return p["id"] == userID(c) },
    "presence-room.{id}": func(c *web.Context, p map[string]string) bool { return auth.LoggedIn(c) },
}.Allow
app.Hub.Identify = func(c *web.Context) (string, any) { return userID(c), map[string]string{"name": userName(c)} }
r.Get("/ws", app.Hub.WebSocket(allow, realtime.WSOptions{}))
```

Channel yang tidak ada di daftar ditolak. Di channel presence, yang baru masuk menerima `presence:here` (daftar orang), yang lain menerima `presence:join` dan `presence:leave`. `app.Hub.Members("presence-room.1")` memberi daftarnya.

**Banyak server.** `app.Hub.UseRedis(ctx, redis.New(redis.Options{Addr: "127.0.0.1:6379"}), "toko")` mengirim setiap event lewat Redis, jadi semua server menerimanya. Daftar anggota presence tetap dihitung per server. Paket `redis` tidak memakai library luar; `cache.Redis{Client: r, Prefix: "toko:"}` memakai Redis untuk cache.

**Klien JavaScript.** Proyek web baru mendapat `public/js/arves.js` (tanpa build, tanpa library), dan layout sudah memuatnya.

```js
Arves.listen("orders", "created", data => console.log(data))
Arves.presence("presence-room.1", { here: list => {}, join: m => {}, leave: m => {} })
Arves.send("chat", { text: "halo" })
```

Tanpa menulis JavaScript: `<tbody data-arves-channel="orders" data-arves-event="row" data-arves-swap="beforeend">` menyisipkan HTML yang dikirim server, dan `<div hx-get="/stats" hx-trigger="arves:created" data-arves-channel="orders">` memuat ulang dengan htmx. Putus koneksi tersambung lagi sendiri.

**Notifikasi webhook (inti) dan paket Telegram/WhatsApp.** Inti framework hanya membawa email, daftar di app (database) dan webhook bertanda tangan. Telegram dan WhatsApp Cloud API adalah paket terpisah, jadi app yang tidak memakainya tidak ikut membawa kodenya.

```bash
arves install telegram    # isi TELEGRAM_BOT_TOKEN di .env
arves install whatsapp    # isi WHATSAPP_TOKEN dan WHATSAPP_PHONE_ID di .env
```

```go
msg := notify.Message{Phone: "6281234567890", TelegramChat: chatID, Title: "Pesanan dikirim",
    Body: "Pesanan #12 diantar.", URL: "https://toko.com/orders/12"}
notify.Send(ctx, msg,
    notify.Webhook(config.Env("NOTIFY_WEBHOOK_URL", ""), config.Env("NOTIFY_WEBHOOK_SECRET", "")), // inti
    notify.Via("telegram"), notify.Via("whatsapp"))                                                 // dari paket
```

- `notify.Webhook` mengirim JSON ke alamat mana pun, misalnya gateway WhatsApp milikmu sendiri, tanpa paket tambahan. Dengan secret, penerima mengecek tanda tangannya dengan `notify.VerifyWebhook(r, secret, 0)`; permintaan lebih dari 5 menit ditolak. Redirect tidak diikuti dan alamat metadata cloud ditolak. Alamat yang diisi pelanggan memakai `notify.CustomerWebhook` (menolak alamat internal). Dalam 5 menit itu permintaan yang sama masih bisa diulang, jadi penerima harus aman kalau menerima dua kali.
- `notify.Via("nama")` memakai saluran yang didaftarkan paket. Kalau paketnya belum dipasang, pengiriman gagal dengan ARV-NTF-001 yang menyebut paket yang perlu dipasang. Paketmu sendiri bisa menambah saluran dengan `notify.Extend("nama", saluran)`.
- Paket WhatsApp memakai WhatsApp Cloud API dari Meta. Meta hanya mengirim teks bebas dalam 24 jam setelah pengguna terakhir menulis; di luar itu isi `WHATSAPP_TEMPLATE` dengan template yang sudah disetujui.
- Saluran yang datanya kosong (tanpa nomor atau chat id) dilewati. Token bot tidak muncul di pesan error.
- Kode paket ada di [packages/telegram](packages/telegram) dan [packages/whatsapp](packages/whatsapp). `arves remove telegram` melepasnya lagi.

**Push ke HP (Firebase).** `arves install fcm` mengirim notifikasi lewat Firebase Cloud Messaging (HTTP v1) tanpa SDK.

```go
c, err := fcmpkg.New(serviceAccountJSON) // berkas dari Firebase console, jangan masuk git
err = c.Send(ctx, tokenHP, fcmpkg.Message{Title: "Pesanan baru", Body: "86 Diamonds", AndroidChannel: "pesanan"})
if errors.Is(err, fcmpkg.ErrUnregistered) { /* hapus token HP itu */ }
```

- `fcmpkg.AndroidConfig(googleServicesJSON, "com.toko.admin")` membaca `google-services.json` supaya admin bisa mengunggahnya lewat web dan APK tidak perlu dibangun ulang.
- Alamat Google ditetapkan di kode; `token_uri` di berkas tidak dipakai. Kunci tidak muncul di pesan error.

**Storage S3.** `storage.S3` bekerja dengan Amazon S3, Cloudflare R2, MinIO, DigitalOcean Spaces dan layanan lain yang memakai API S3, tanpa SDK.

```go
disk := storage.S3{Region: "ap-southeast-1", Bucket: "toko-files",
    Key: config.Env("S3_KEY", ""), Secret: config.Env("S3_SECRET", "")}
// R2:    Endpoint "https://<akun>.r2.cloudflarestorage.com", Region "auto"
// MinIO: Endpoint "http://127.0.0.1:9000", PathStyle true
link, _ := disk.Presign("struk/12.pdf", 10*time.Minute) // link sementara untuk bucket privat
```

Tanpa `BaseURL`, `disk.URL(name)` memberi link bertanda tangan yang berlaku 1 jam.

**Dokumentasi untuk AI.** [llms.txt](llms.txt) berisi daftar isi dokumentasi dan [llms-full.txt](llms-full.txt) berisi semuanya dalam satu file. Keduanya dibuat dari README, AGENTS.md dan docs/ dengan `go run ./internal/docsgen`; tes gagal kalau lupa dijalankan.

## Situs dokumentasi dan uji layanan asli (tahap 16)

**Situs dokumentasi.** README, AGENTS.md, docs/ dan packages/ dijadikan situs HTML statis (mode terang dan gelap, menu samping, nyaman di HP) oleh `go run ./internal/docsgen -site _site`. Workflow `docs` membangunnya setiap ada perubahan di main dan menerbitkannya di GitHub Pages: https://ardiputra614.github.io/arves-go/. Situs baru terbit setelah GitHub Pages diatur sekali di **Settings > Pages > Source: GitHub Actions**. Selama Pages mati atau masih **Deploy from a branch** (GitHub hanya menampilkan README apa adanya), workflow tetap hijau dan memberi catatan. Situs juga menyertakan llms.txt.

**Uji ke layanan asli.** [docs/uji-layanan.md](docs/uji-layanan.md) menjelaskan langkah demi langkah cara mendapatkan token dan menjalankan tes yang benar-benar mengirim pesan Telegram, WhatsApp, webhook ke gateway milikmu, dan menyimpan file di Amazon S3, Cloudflare R2 atau MinIO. Tes ini hanya jalan kalau variabelnya diisi. CI sendiri sudah menguji `storage.S3` ke server MinIO sungguhan dan Redis sungguhan setiap ada perubahan.

`storage.S3` juga punya `CreateBucket()` untuk MinIO baru atau persiapan tes.

## Multi-tenant dan audit keamanan (Desember 2026)

**Multi-tenant.** Satu aplikasi bisa melayani banyak toko atau kantor dengan data terpisah. Tenant dibaca dari subdomain atau header, lalu setiap query model tenant otomatis dibatasi ke tenant itu.

```go
// rute: toko1.contoh.com, toko2.contoh.com
r.Use(tenant.Middleware(tenant.FromSubdomain("contoh.com"), func(r *http.Request, id string) bool {
    return anggotaAktif(r, id) // pengguna login, anggota, dan tenant tidak diblokir
}))

type Invoice struct {
    database.Model
    database.BelongsToTenant // kolom tenant_id (angka); BelongsToTenantKey untuk teks
    Number string
}

// migrasi
t.TenantID() // tenant_id BIGINT + index; t.TenantKey() untuk teks

invoices, err := database.For[Invoice](db).Get(c.Context()) // hanya milik tenant ini
```

- Tanpa tenant di context, query model tenant ditolak (ARV-DB-017), bukan diam-diam membaca semua data.
- `Create`, `CreateMany` dan `Save` mengisi `tenant_id` sendiri; menulis `tenant_id` tenant lain ditolak (ARV-DB-018). `Update` tidak boleh mengubah `tenant_id`.
- `Upsert` pada model tenant wajib memakai `tenant_id` di kolom unik (ARV-DB-019).
- Relasi, soft delete bertingkat, `Count`, `Delete`, `Restore`, `ForceDelete` ikut dibatasi.
- `WithoutTenant("alasan")` membuka semua tenant, khusus untuk admin pusat atau laporan; tanpa alasan ditolak (ARV-DB-023), dan `app.DB.GuardCrossTenant` bisa melarangnya.
- SQL mentah ke tabel tenant: `db.TenantQuery`/`db.TenantExec` mengisi tanda `{tenant}` dengan tenant request.
- Job queue membawa tenant pembuatnya, jadi handler job membaca data tenant yang sama.
- `tenant.Key(ctx, "produk")` untuk kunci cache dan `tenant.Path(ctx, "logo.png")` untuk path storage, supaya cache dan file juga terpisah. Lebih aman lagi: `cache.ForTenant(store)` dan `storage.ForTenant(ctx, disk)` memisahkan sendiri dan menolak bekerja tanpa tenant.
- `WithoutTenant` dicatat sebagai jejak audit (`app.DB.OnCrossTenant`). Detail: [docs/multi-tenant-security.md](docs/multi-tenant-security.md).
- `tenant.Middleware(resolve, allow)`: tanpa tenant sah jawab 404; `allow` (misal cek pengguna anggota tenant) menolak dengan 403. `allow` nil menolak semua; halaman publik per tenant pakai `tenant.Public(resolve)`.

**Perubahan dari audit.** Laporan lengkap ada di [docs/audit-2026-12.md](docs/audit-2026-12.md). Dokumen pendukung: [arsitektur](docs/arsitektur.md), [checklist keamanan](docs/keamanan.md), [performa dan benchmark](docs/performa.md), [panduan upgrade](docs/upgrade.md). Yang perlu diketahui saat memakai:
- CORS `Origins: ["*"]` tidak pernah mengirim credentials. Butuh cookie lintas domain? Tulis origin satu per satu.
- `middleware.RateLimit` tidak lagi membuat goroutine, memegang paling banyak 100.000 klien, dan menghitung IPv6 per /64. Batasnya per server; untuk batas bersama banyak server pakai `middleware.RateLimitWith` dengan `RedisRateStore` ([docs/distributed-rate-limit.md](docs/distributed-rate-limit.md)).
- `queue.Options` punya `Timeout` (bawaan 5 menit, context job dibatalkan) dan `Grace` (bawaan 25 detik, waktu job selesai saat worker berhenti). Percobaan ulang menunggu paling lama 1 jam.
- Pool koneksi database punya batas bawaan: 10 koneksi terbuka, 5 menganggur. Ubah lewat `MaxOpen` dan `MaxIdle`.
- Saat server berhenti, koneksi SSE dan WebSocket ditutup rapi dan koneksi database ditutup.
- `backup.Run` mengecek file baru sebelum menghapus backup lama. `backup.Restore` mengecek file dulu; restore SQLite memindah database lama ke `*.before-restore-<waktu>`. Restore MySQL/MariaDB memakai database staging lalu satu `RENAME TABLE` atomik ([docs/backup-restore.md](docs/backup-restore.md)).
- `Where("kolom", nil)` menjadi `IS NULL`.
- Upload menolak file kosong dan semua jenis HTML/SVG/XML. Tanpa `Types` hanya JPEG, PNG, GIF, WebP, PDF, teks dan ZIP; file yang lebih besar dari batas atau terpotong tidak pernah disimpan.
- Bind form menolak angka yang tidak muat di tipe kolomnya (misal 300 ke `int8`) serta `NaN`/`Inf`; aturan `numeric` juga. Backup PostgreSQL mengirim password lewat `PGPASSWORD`, bukan argumen perintah. Restore tetap jalan walau `pg_restore` lebih baru dari server (lewat `psql`, butuh `psql` terpasang), dan backup MariaDB jalan dengan `mysqldump` dari MySQL 8.
- Di belakang Nginx/Caddy, app membaca IP pengunjung dari `X-Forwarded-For` hanya kalau datang dari `TRUSTED_PROXIES` (bawaan proxy di mesin yang sama). Tanpa ini semua pengunjung terlihat sebagai proxy dan berbagi satu batas rate limit. `middleware.IsHTTPS(r)` juga membaca `X-Forwarded-Proto` dari proxy yang sama, untuk cookie `Secure`. Di production, `TRUSTED_PROXIES` yang mempercayai semua orang ditolak, `HSTS=host` atau `HSTS=off` mengatur HSTS, dan `/metrics` butuh `METRICS_TOKEN`. Lihat [docs/deploy.md](docs/deploy.md).
- Putaran cek produksi: `Query.WhereContains(teks, kolom...)` untuk kotak pencarian (tidak peka huruf besar/kecil di semua database, `%` `_` `[` dicari apa adanya; panel memakainya), `database.EscapeLike`, kirim email SMTP berhenti setelah `mail.SendTimeout` (bawaan 2 menit), sesi di atas 3.900 byte tidak disimpan dan dicatat di log (simpan data besar di database), klien Redis mengulang sekali kalau koneksi di pool sudah ditutup server, `Push` ke queue memori yang penuh berhenti saat context pemanggil selesai.
- Scheduler bisa berbagi kunci lewat database atau Redis (`UseLock`), sehingga `OnOneServer()` jalan di satu server saja dan task yang masih berjalan tidak dimulai lagi oleh `schedule:run` berikutnya. Tanpa `UseLock`, kunci hanya berlaku di satu proses. Saat berhenti, `schedule:work` menunggu task yang sedang jalan; panic di task menjadi error.
- CI menjalankan `govulncheck` untuk dependensi, menjalankan setiap benchmark sekali, dan membangun app baru hasil `arves new` + `make:auth`.
- Kerja di repo framework: `make check`, `make race`, `make bench`, `make docs`, `make newapp`.
- `APP_DEBUG=true` di production menghentikan app saat start (ARV-CFG-008), kecuali `APP_DEBUG_IN_PRODUCTION=true`; `APP_KEY` yang lemah juga ditolak (ARV-CFG-007).
- Body form multipart yang melewati `BodyLimit` dijawab 413; `SaveUpload` memberi pesan "is too large". File sementara multipart dihapus otomatis oleh server Go setelah request.

## Production hardening (Desember 2026)

Ringkasan: [docs/production-hardening.md](docs/production-hardening.md). Laporan: bagian "Putaran 6" di [docs/audit-2026-12.md](docs/audit-2026-12.md).

- **Token API dengan scope:** `auth.IssueTokenWith(ctx, db, userID, auth.TokenOptions{Scopes: []string{"products:read"}, TTL: ..., Tenant: "acme"})`, lalu `auth.RequireScopes("products:read")` atau `auth.ResourceScopes("products")`. Token tanpa scope tidak mendapat izin. [docs/api-token-scopes.md](docs/api-token-scopes.md)
- **Sesi yang bisa dicabut:** bawaan di semua app dengan database. Logout menghapus perangkat di server sehingga salinan cookie tidak bisa dipakai lagi; `auth.TrackWith(db, auth.TrackOptions{MaxSessions, IdleTimeout})` menambah batas perangkat dan batas waktu diam; `auth.RotateSession` setelah perubahan hak; `LogoutDevice`, `LogoutOthers`, `LogoutEverywhere`, `PruneDevices`. [docs/session-management.md](docs/session-management.md)
- **Rate limit Redis** untuk banyak server, atomik, dengan kebijakan gagal `RateFailClosed` (bawaan), `RateFailOpen` atau `RateFailLocal`; kunci per pengguna/token lewat `auth.RateKey`. [docs/distributed-rate-limit.md](docs/distributed-rate-limit.md)
- **Presence lintas server:** `hub.UseRedis` membagi daftar anggota, dengan heartbeat dan TTL; `realtime.InTenant` dan `realtime.TenantChannel` untuk channel per tenant. [docs/realtime-presence.md](docs/realtime-presence.md)
- **Health:** setiap app langsung punya `/health` (sama dengan `/healthz` dan `/livez`: proses hidup, tanpa menyentuh database) dan `/readyz` (cek database dan migrasi yang belum jalan otomatis, tambah dengan `app.HealthCheck`). `DB_MIGRATE_ON_START=true` menjalankan migrasi yang belum jalan sebelum server menyala (untuk deploy tanpa release command seperti ARVEDEPLOY; app dengan fungsi serve sendiri memanggil `app.MigrateOnStart(ctx)`). Metrics Prometheus opsional dengan `METRICS_ENABLED=true` (dan `METRICS_TOKEN`). `redis.Client.Ping`, `queue.Database.Check`, `queue.Memory.Check`, `schedule.Scheduler.Check`.
- **Queue:** payload dari input pengguna tidak bisa lagi memilih tenant job-nya.
- **Benchmark nyata** dengan kondisi pengukuran: [docs/performa.md](docs/performa.md).
- **Contoh SaaS** yang dikompilasi dan dites: `examples/saas` (tenant dari header dengan cek keanggotaan, produk per tenant, token ber-scope yang diikat tenant, kunci akun, rate limit yang bisa lewat Redis).

## Pengaturan `.env`

Lihat [.env.example](.env.example).

## Tahapan

1. **Inti web** (selesai): config, router, context, view, middleware, error 3 baris.
2. **Database** (selesai): koneksi, query builder, relasi, migrasi, seeder, soft delete, CRUD massal.
3. **CLI `arves`** (selesai): `new`, `serve`, generator `make:*`, migrate, db:seed.
4. **Form dan keamanan** (selesai): validasi, sesi, CSRF, flash, rate limit, upload aman, enkripsi, link bertanda tangan.
5. **Auth dan layanan** (selesai): auth, token API, izin, 2FA, SEO, cache, email, queue, scheduler, realtime, backup, storage, notifikasi, maintenance, terjemahan.
6. **Alat, tes dan deploy** (selesai): frontend opsional, `arvestest`, fuzzing, benchmark, CI 4 database, `arves check`, Docker, ARVEDEPLOY.
7. **Paket dan ARVES Panel** (selesai): `arves install`, `remove`, `make:package`, panel admin modern dengan `make:resource`.
8. **Contoh nyata** (selesai): app katalog di `examples/katalog`.
9. **Pelengkap** (selesai): verifikasi email di `make:auth`, WebSocket, update otomatis saat data berubah, upsert SQL Server, cek panel di Chrome.
10. **CLI lengkap** (selesai): generator job, mail, notifikasi, event, channel, request, view, komponen, widget; migrate:fresh, model:prune, queue:failed/retry, schedule:list/run, backup:verify/clean, log harian dan log:tail, explain, key:rotate, test, doctor --fix, file:restore, agents:update, upgrade.
11. **Auth lengkap** (selesai): lupa password, ingat saya, konfirmasi password, kode cadangan 2FA, daftar perangkat dan keluar dari perangkat lain, login Google dan GitHub.
12. **API** (selesai): `make:api-resource`, `api.Map`/`api.NewPage`, versi API dengan header Deprecation dan Sunset, `api:docs` untuk OpenAPI 3.1.
13. **Tailwind** (selesai): Tailwind CSS v4 bawaan tanpa Node, unduhan dengan checksum terkunci, watch saat `serve`, minify saat `build`, `--no-tailwind`.
14. **Realtime, notifikasi, S3** (selesai): channel privat dan presence, Redis untuk banyak server dan cache, klien `arves.js`, notifikasi webhook bertanda tangan, storage S3 tanpa SDK, llms.txt.
15. **Paket notifikasi** (selesai): Telegram dan WhatsApp Cloud API keluar dari inti menjadi paket resmi (`arves install telegram`, `arves install whatsapp`), dipakai lewat `notify.Via`.
16. **Situs dokumentasi dan uji layanan asli** (selesai): situs HTML dari docs dengan GitHub Pages, panduan dan tes ke Telegram, WhatsApp, webhook, S3/R2/MinIO, CI menguji S3 ke MinIO.
17. **Audit dan multi-tenant** (Desember 2026): perbaikan keamanan dan ketahanan dari [docs/audit-2026-12.md](docs/audit-2026-12.md), paket `tenant` dan isolasi data di ORM.

Rencana lengkap ada di dokumen rencana proyek. Progres terbaru ada di [AGENTS.md](AGENTS.md).

## Lisensi

MIT. Lihat [LICENSE](LICENSE).
