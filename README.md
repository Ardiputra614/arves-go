# ARVES GO

Framework web Go bergaya Laravel. HTML dirender di server (siap untuk htmx), mudah ditulis, cepat, aman, dan ramah SEO. Perintah CLI nanti: `arves`.

> Status: **tahap 4 (form dan keamanan)**. Belum ada auth lengkap, email dan queue. Lihat [Tahapan](#tahapan).

## Coba dalam 1 menit

```bash
git clone https://github.com/Ardiputra614/arves-go
cd arves-go/examples/halo
go run .
```

Buka http://localhost:8080. Butuh Go 1.24 atau lebih baru.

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
| `config` | Baca `.env`, nilai bawaan, validasi saat start (APP_ENV, APP_LANG, APP_TIMEZONE, APP_PORT, APP_KEY wajib di production). |
| `router` | Route per method, route bernama, `URL(name, params...)`, group, static file, 404 dan 405 rapi. Nama rute ganda ketahuan saat start, lengkap dengan file dan baris. |
| `web` | `Context`: `Param`, `Query`, `Form`, `View`, `JSON`, `Text`, `Redirect` (hanya ke path lokal, aman dari open redirect), dukungan htmx (`IsHTMX`, `HX-Redirect`). |
| `view` | Layout, komponen, halaman dari `resources/views`. Data otomatis di-escape. Helper `asset`, `route`, `rupiah`, `date`, `datetime`, `dict`, `upper`, `lower`. Reload otomatis saat local. |
| `middleware` | Request ID, log per request, header keamanan (CSP, nosniff, HSTS di production), batas ukuran body, CORS. |
| `foundation` | Merakit semuanya, `/healthz`, timeout server, berhenti dengan rapi saat Ctrl+C. |
| `errs` | Format error 3 baris dengan kode, file dan baris. |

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

- Semua nilai dikirim sebagai parameter, dan nama kolom dicek, jadi aman dari SQL injection.
- `With(...)` memuat relasi dengan satu query per relasi, bukan satu per baris. Saat `APP_DEBUG=true`, query yang sama yang berjalan 5 kali atau lebih dalam satu request dicatat sebagai peringatan `ARV-DB-N1`.
- Waktu disimpan dalam UTC dan ditampilkan sesuai `APP_TIMEZONE` lewat helper `date` dan `datetime`.

### CRUD banyak data sekaligus

```go
n, err := q.CreateMany(ctx, rows)  // dipecah per batch sesuai batas parameter tiap database, dalam satu transaksi
n, err = q.Where("category_id", 2).Update(ctx, map[string]any{"price": 0}) // update massal
n, err = q.Where("stock", 0).Delete(ctx)                                    // hapus massal (soft jika model SoftDeletes)
n, err = q.Upsert(ctx, rows, []string{"sku"}, []string{"name", "price"})    // ON CONFLICT / ON DUPLICATE KEY
report, err := database.Bulk(ctx, app.DB, rows, validate, database.BulkOptions{}) // untuk POST /api/v1/products/bulk
```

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
| `arves new <nama> [--api] [--db ...] [--lang id]` | proyek baru lengkap dengan `.env`, `APP_KEY`, AGENTS.md |
| `arves serve` | build, jalankan, dan restart saat `.go`, `.html`, `.css`, `.js` atau `.env` berubah |
| `arves make:controller Product` | `app/controllers/product.go` |
| `arves make:model Product -m` | `app/models/product.go` dan migrasi `create_products` |
| `arves make:migration add_stock_to_products` | file migrasi baru dengan tanggal |
| `arves make:seeder Product` / `make:middleware Auth` | seeder dan middleware |
| `arves migrate`, `migrate:rollback [n]`, `migrate:status` | menjalankan migrasi milik app |
| `arves db:seed [nama...]` | menjalankan seeder |
| `arves route:list` | daftar rute bernama |
| `arves key:generate` | APP_KEY baru di `.env` |

Perintah database dan rute dijalankan lewat app itu sendiri (`go run . migrate`), jadi migrasi dan seeder yang dipakai selalu milik proyek. Di kode app, `errs.Exit(app.Start())` menjalankan server atau perintah tersebut. `make:*` tidak pernah menimpa file yang sudah ada.

Proyek baru mengambil framework dari branch `main` (atau versi di `ARVES_VERSION`). Untuk mengembangkan framework secara lokal: `arves new toko --framework ../arves-go`.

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

Aturan: `required`, `omitempty`, `min`, `max`, `len`, `email`, `url`, `in=a|b`, `numeric`, `alpha`, `alphanum`, `uuid`, `date`, `confirmed`. Untuk aturan khusus, tulis method `Check(e validate.Errors)` di struct. Pesan mengikuti `APP_LANG`. Hanya field yang punya tag `form` atau `json` yang diisi, jadi pengguna tidak bisa mengisi field lain (mass assignment). Angka seperti `125.000` dibaca sebagai 125000.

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

Saat bukan mode API, setiap request punya sesi di cookie terenkripsi (HttpOnly, SameSite=Lax, Secure di production). `c.Session().Put/Get/Forget/Flash`, dan `Regenerate()` saat login atau logout. POST, PUT, PATCH dan DELETE wajib membawa token CSRF lewat `{{csrf_field .}}` atau header `X-CSRF-Token` (untuk htmx, ambil dari `<meta name="csrf-token">`). Tanpa token, jawabannya 419.

### Lainnya

- **Rate limit:** `r.Use(middleware.RateLimit(5, time.Minute, nil))`, jawab 429 dengan `Retry-After`.
- **Upload aman:** `name, err := c.SaveUpload("photo", "storage/uploads", web.UploadRules{Types: []string{"image/png", "image/jpeg"}})` mengecek isi file asli, ukuran, dan memberi nama acak.
- **Enkripsi kolom:** `` Phone secure.Encrypted `db:"phone"` `` disimpan terenkripsi AES-256-GCM dengan `APP_KEY`.
- **Link bertanda tangan:** `app.Keys.SignURL("/invoices/7/download", 24*time.Hour)` dan middleware `app.Signed`.
- **Rotasi kunci:** pindahkan kunci lama ke `APP_PREVIOUS_KEYS`; data dan link lama tetap terbaca.
- **Panggil URL dari pengguna:** `safehttp.Get(ctx, url)` menolak alamat privat, loopback dan metadata cloud (SSRF).
- **Tes serangan:** folder `security/` mencoba XSS, CSRF, SQL injection, open redirect, cookie palsu, mass assignment, path traversal, upload palsu, SSRF, link palsu dan brute force.

## Pengaturan `.env`

Lihat [.env.example](.env.example).

## Tahapan

1. **Inti web** (selesai): config, router, context, view, middleware, error 3 baris.
2. **Database** (selesai): koneksi, query builder, relasi, migrasi, seeder, soft delete, CRUD massal.
3. **CLI `arves`** (selesai): `new`, `serve`, generator `make:*`, migrate, db:seed.
4. **Form dan keamanan** (sedang): validasi, sesi, CSRF, flash, rate limit, upload aman, enkripsi, link bertanda tangan.
5. Auth, SEO, cache, email, queue, scheduler, realtime.
6. Frontend opsional, tes, CI, deploy, `arves check`.
7. Paket opsional dan ARVES Panel.
8. Contoh nyata.

Rencana lengkap ada di dokumen rencana proyek. Progres terbaru ada di [AGENTS.md](AGENTS.md).

## Lisensi

MIT. Lihat [LICENSE](LICENSE).
