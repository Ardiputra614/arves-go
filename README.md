# ARVES GO

Framework web Go bergaya Laravel. HTML dirender di server (siap untuk htmx), mudah ditulis, cepat, aman, dan ramah SEO. Perintah CLI nanti: `arves`.

> Status: **tahap 1 (inti web)**. Belum ada CLI, database, atau auth. Lihat [Tahapan](#tahapan).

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

## Pengaturan `.env`

Lihat [.env.example](.env.example).

## Tahapan

1. **Inti web** (sedang): config, router, context, view, middleware, error 3 baris.
2. Database: koneksi, query builder, relasi, migrasi, seeder, soft delete, CRUD massal.
3. CLI `arves`: `new`, `serve`, generator `make:*`.
4. Keamanan dan validasi: CSRF, session, auth, validasi form.
5. Email, queue, scheduler, realtime.
6. Backup, banyak database, `arves check`.
7. Paket opsional dan ARVES Panel.
8. Contoh nyata.

Rencana lengkap ada di dokumen rencana proyek. Progres terbaru ada di [AGENTS.md](AGENTS.md).

## Lisensi

MIT. Lihat [LICENSE](LICENSE).
