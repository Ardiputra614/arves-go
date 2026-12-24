# Arsitektur ARVES GO

ARVES GO adalah kumpulan paket Go kecil. Aplikasi memakai yang dibutuhkan saja; paket yang tidak di-import tidak ikut masuk binary.

## Alur satu request

1. `foundation.App` membuat `http.Server` dan memasang middleware bawaan: request id, log, header keamanan, batas body (bawaan 10 MB), lalu CORS kalau diatur.
2. `router` (di atas chi) mencocokkan rute bernama dan grup middleware milik aplikasi, misalnya `auth.Required`, `tenant.Middleware`, `middleware.RateLimit`.
3. Handler menerima `*web.Context`: `Bind`/`Validate` untuk input, `Session` untuk sesi dan CSRF, `View`/`JSON`/`Redirect` untuk jawaban.
4. Error yang dikembalikan handler diubah `web.Kernel` menjadi halaman atau JSON `application/problem+json` dengan kode `ARV-...`. Detail teknis hanya tampil saat `APP_DEBUG=true`.

## Paket inti

| Paket | Tanggung jawab |
|---|---|
| `config` | baca `.env`, cek nilai, zona waktu |
| `errs` | error 3 baris EN/ID dengan kode |
| `web` | Context, Kernel, sesi, CSRF, bind, upload |
| `router`, `view`, `middleware` | rute, template `html/template`, middleware umum |
| `foundation` | merakit semua, perintah app, jalan dan berhenti rapi |
| `database`, `database/migrate`, `database/seed` | koneksi, query builder `For[T]`, relasi, migrasi |
| `tenant` | tenant dari subdomain/header, dipakai ORM, queue, cache, storage |
| `auth`, `secure`, `validate`, `safehttp`, `htmlclean` | login, token, 2FA, enkripsi, validasi, HTTP keluar anti SSRF, pembersih HTML |
| `queue`, `schedule`, `backup` | job latar, jadwal, backup dan restore |
| `cache`, `storage`, `mail`, `notify`, `realtime`, `redis` | layanan pendukung; Redis opsional |
| `panel`, `api`, `oauth` | ARVES Panel, resource API dan OpenAPI, login Google/GitHub |

Ketergantungan berjalan satu arah: paket layanan memakai `database`, `web` dan `errs`, tidak sebaliknya. `go vet` dan build CI akan gagal kalau ada import melingkar.

## Siklus hidup

- **Start:** `foundation.New` membaca config, membuka database (pool bawaan 10 koneksi), memuat view dan bahasa.
- **Jalan:** `app.Run()` melayani HTTP; `arves queue:work` dan `arves schedule:work` adalah proses terpisah dengan binary yang sama.
- **Berhenti:** saat SIGINT/SIGTERM, server berhenti menerima request baru, SSE dan WebSocket ditutup rapi, request yang berjalan diberi waktu selesai, lalu database ditutup. Worker queue memberi job waktu `Grace` (bawaan 25 detik); scheduler menunggu task yang sedang jalan.

## Context

Setiap query, job dan task menerima `context.Context`. Request yang dibatalkan browser membatalkan query-nya. Tenant dibawa lewat context (`tenant.With`), termasuk ke job queue.

## Di mana menambah fitur

- Error baru: kode di `errs/catalog.go` (EN dan ID).
- Celah baru: tes di `security/` atau di paket terkait, yang gagal di kode lama.
- Jalur query baru: lewat `q.scoped(ctx)` supaya tenant dan soft delete ikut berlaku.
