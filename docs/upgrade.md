# Panduan upgrade

Naikkan versi framework di aplikasi:

```bash
arves upgrade            # versi terbaru
arves upgrade --to=v0.x  # versi tertentu
go test ./...
arves check
```

`arves upgrade` menjalankan `go get`, mengubah kode lama ke bentuk baru di tempat yang dikenalnya (lalu mencetak file yang diubah), menjalankan `gofmt`, `go mod tidy`, build dan `go vet`. Kalau build gagal, ia menunjuk halaman ini. Setelah itu jalankan `arves migrate` kalau ada migrasi baru dari paket yang kamu pakai, dan `arves agents:update` untuk memperbarui AGENTS.md proyek.

## Audit keamanan 27 Desember 2026

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| `tenant.Middleware(resolve, nil)` menolak semua request (403, ARV-TNT-001). | Halaman per tenant yang memang publik berhenti bisa dibuka. | Ganti dengan `tenant.Public(resolve)`, atau beri fungsi `allow`. |
| Token yang diikat tenant ditolak di rute tanpa `tenant.Middleware`. | Rute seperti `/api/me` tanpa tenant menjawab 403 untuk token itu. | Pasang `tenant.Middleware` di rute yang dipakai token tenant, atau pakai token tanpa tenant. |
| `WithoutTenant()` tanpa alasan gagal di model tenant (ARV-DB-023). | Query admin/laporan tanpa alasan error. | Isi alasan: `WithoutTenant("laporan bulanan")`. |
| `Update`, `UpdateMany`, `Increment` dan `Upsert` menolak `tenant_id` dengan huruf apa pun. Upsert model tenant di MySQL/MariaDB tidak mengubah baris tenant lain. | Upsert yang menabrak indeks unik tanpa `tenant_id` di baris tenant lain tidak mengubah apa pun. | Sertakan `tenant_id` di semua indeks unik tabel tenant. |
| Rate limit memori tidak lagi membuang counter yang masih berjalan. | Saat lebih dari 100.000 key, key baru berbagi counter dan lebih cepat kena batas. | Banyak server atau sangat ramai: `RedisRateStore`. |
| Upload tanpa `Types` hanya menerima JPEG, PNG, GIF, WebP, PDF, teks dan ZIP (termasuk DOCX/XLSX). | Jenis lain (video, audio, biner) sekarang ditolak. | Tulis jenisnya di `UploadRules.Types`. |
| `tenant.Path` membuang `..` dari nama. | Tidak ada untuk nama biasa. | Tidak ada. |
| Production: request yang login dijawab 503 kalau tabel `user_sessions` tidak ada. Di semua lingkungan: 503 kalau database sesi tidak bisa ditanya. | App production yang belum `arves migrate` tidak bisa dipakai user yang login. | `arves migrate`, atau `SESSION_TRACKING=optional`. |
| OAuth: `TokenURL`/`UserURL` wajib https dan host dikenal; redirect tidak diikuti. | Provider buatan sendiri yang token-nya di host lain ditolak. | Isi `Provider.AllowHosts`. |
| `notify.Webhook` dan `PostJSON` tidak mengikuti redirect dan menolak alamat link-local. | Penerima yang menjawab 301/302 sekarang dianggap gagal. | Pakai alamat akhirnya. |
| `safehttp` membatasi jawaban 10 MB, menolak redirect https ke http dan beberapa rentang IPv6 lama. | Unduhan besar lewat `safehttp` gagal dengan `ErrTooLarge`. | `Options{MaxResponse: ...}` (negatif: tanpa batas). |
| `Local.Public()` tidak menyajikan folder `tenants/`. | Link publik ke file tenant menjawab 404. | Sajikan lewat handler yang memeriksa tenant, atau `PublicTenants: true` kalau memang publik. |
| Channel realtime `tenant.<id>.*` hanya untuk request tenant itu. | Rute `/events` atau `/ws` tanpa `tenant.Middleware` menjawab 403 untuk channel tenant. | Pasang `tenant.Middleware`; admin lintas tenant: `Hub.CrossTenant`. |
| Stream SSE/WebSocket dibatasi 100 per client dan 10.000 per server. | Di atasnya 429. | `Hub.MaxPerClient`, `Hub.MaxConnections`. |
| Production: `/metrics` butuh `METRICS_TOKEN`. Di luar production, request lewat proxy tanpa token ditolak. | Scraper tanpa token mendapat 404. | Isi `METRICS_TOKEN`. |
| Production menolak `TRUSTED_PROXIES` dengan prefix di bawah `/8` (ARV-CFG-009). | App berhenti saat start. | Tulis alamat proxy yang sebenarnya. |
| Baru, opsional: `AUTOBLOCK_LIMIT`, `API_TOKEN_MAX_DAYS`, `route:list --open`. App baru mendapat 100 dan 90 di `.env`. | App lama tidak berubah sampai variabelnya diisi. Kolom `route:list` bertambah. | Isi di `.env` kalau mau. |
| Workflow CI dari `arves new` memakai action yang dipaku ke commit dan `govulncheck` berversi. | App lama tidak berubah. | Salin `.github/workflows/ci.yml` dari app baru kalau mau. |
| Paket `payment` dan `wagateway` tidak mengikuti redirect ke host lain. | Tidak ada untuk gateway resmi. | Tidak ada. |
| App baru dari `make:auth` membatasi email reset per akun. | App lama tidak berubah. | Salin `resetGuard` dari stub kalau perlu. |

## Dari versi sebelum audit Desember 2026

Perubahan perilaku yang perlu dicek. Semua API lama tetap ada.

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| CORS `"*"` tidak lagi mengirim `Access-Control-Allow-Credentials`. | Frontend di domain lain yang mengandalkan cookie dengan `"*"` berhenti mengirim cookie. | Tulis origin satu per satu di `CORSOptions.Origins`. |
| `Where("kolom", nil)` menjadi `IS NULL`. | Sebelumnya tidak pernah cocok; sekarang mengembalikan baris yang NULL. | Periksa query yang sengaja memakai nil. |
| Pool database punya batas bawaan (10/5). | Beban sangat tinggi bisa antre menunggu koneksi. | Naikkan `DB_MAX_OPEN` kalau perlu. |
| Upload menolak semua jenis XML dan file kosong. | File XML yang dulu diterima sekarang ditolak. | Kalau benar-benar butuh XML, simpan lewat handler sendiri dengan nama acak dan sajikan sebagai unduhan. |
| `storage.Local` menyimpan file dengan izin 0640 dan `URL` meng-escape nama. | Link untuk nama dengan spasi atau `?` sekarang berbentuk `%20`, `%3F`. | Tidak ada; link lama tetap jalan di browser. |
| Queue: job dibatalkan setelah `Timeout` (bawaan 5 menit). | Job yang lebih lama dari 5 menit dihentikan dan dicoba ulang. | Atur `queue.Options{Timeout: ...}`. |
| `RegisterMigrations()` aman dipanggil berkali-kali. | Tidak ada. | Tidak ada. |
| Tabel baru opsional: `schedule_locks`. | Hanya kalau memanggil `schedule.RegisterMigrations()`. | `arves migrate`. |
| Fitur baru opsional: `tenant`, `BelongsToTenant`, `VerifyTOTPStep`, `RevokeTokens`, `Schedule.UseLock`. | Tidak ada sampai dipakai. | Lihat README. |

Daftar lengkap ada di [audit-2026-12.md](audit-2026-12.md).

## Production hardening (Desember 2026, putaran 6)

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| Production menolak start dengan `APP_DEBUG=true` (ARV-CFG-008). | App yang sengaja debug di production berhenti saat start. | `APP_DEBUG=false`, atau `APP_DEBUG_IN_PRODUCTION=true` kalau memang sengaja. |
| Production menolak `APP_KEY` lemah (ARV-CFG-007). | Kunci pendek atau berulang tidak diterima. | `arves key:generate`; kunci lama ke `APP_PREVIOUS_KEYS`. |
| `WhereRaw` menolak kondisi tidak utuh (ARV-DB-020): kurung/kutip tidak tertutup, `--`, `/*`, `;`, dan `#` di MySQL. | Kondisi mentah yang memakai komentar atau `;` gagal. | Tulis satu kondisi utuh dengan `?`. Operator `#` PostgreSQL tetap boleh. |
| Restore MySQL/MariaDB memakai database staging dan `RENAME TABLE`. | Butuh hak CREATE/DROP database; database dengan view, trigger, procedure atau event ditolak. Tabel lama disimpan di `NAMA_old_WAKTU`. | Beri hak, atau `backup.Options{Direct: true}` untuk cara lama (tidak atomik). Hapus `NAMA_old_WAKTU` setelah yakin. |
| Nama file backup memuat mikrodetik dan bagian acak (`default_2026-12-20_021500.123456-ab12cd.sql.gz`). | Skrip luar yang mengurai nama file harus menyesuaikan. | `backup.List` tetap mengurutkan dari yang terbaru. |
| Job queue selalu dibungkus amplop (`_arves_tenant`, `_arves_payload`). | Worker versi lama yang membaca job dari versi baru menerima amplopnya. Job lama tetap dibaca versi baru. | Saat deploy rolling, perbarui worker dulu atau kosongkan antrean. |
| `/healthz` tetap; ada `/livez` dan `/readyz` baru. | Rute `/livez`, `/readyz` (dan `/metrics` kalau dinyalakan) terpakai. | Pindahkan rute app sendiri dengan nama itu. |
| `auth.Login`/`auth.Logout` di bawah `auth.Track` langsung mencatat dan menghapus perangkat. | Salinan cookie lama tidak berlaku lagi setelah logout. | Tidak ada. |
| `auth.Track` tidak lagi mencatat request yang login lewat token API sebagai perangkat. | Baris `user_sessions` untuk klien API berhenti bertambah. | Tidak ada. |
| Kolom baru opsional `api_tokens.scopes` dan `api_tokens.tenant`. | Hanya untuk `IssueTokenWith`. `IssueToken` dan `Bearer` jalan tanpa kolom ini. | Migrasi dengan `auth.AddTokenScopes` (lihat [api-token-scopes.md](api-token-scopes.md)). |
| `hub.UseRedis` juga membagi daftar anggota presence lewat Redis. | `Members` dan `presence:here` sekarang memuat anggota semua server; ada satu goroutine heartbeat per hub. | Tidak ada. |
| Fitur baru opsional: `cache.ForTenant`, `storage.ForTenant`, `realtime.InTenant`/`TenantChannel`, `DB.OnCrossTenant`, `WithoutTenant("alasan")`, `middleware.RateLimitWith`/`RedisRateStore`, `auth.RequireScopes`/`ResourceScopes`/`RateKey`, `auth.TrackWith`/`RotateSession`/`PruneDevices`, `app.HealthCheck`, `METRICS_ENABLED`. | Tidak ada sampai dipakai. | Lihat [production-hardening.md](production-hardening.md). |

## Cookie sesi, time:utc, upload dan pengaturan Panel

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| Pengunjung baru hanya diberi cookie sesi kalau perlu. | Halaman tanpa form bisa di-cache bersama. Kode yang memakai `c.Session()`, `web.SessionFrom` atau `{{csrf_field .}}` bekerja seperti sebelumnya. | Untuk membuat halaman publik tanpa cookie di app lama, di layout tulis `{{if not (index . "Public")}}<meta name="csrf-token" content="{{csrf_token .}}">{{end}}` dan kirim `"Public": true` dari handler. |
| Respons yang membawa cookie atau token CSRF tidak lagi boleh `Cache-Control: public`; diubah jadi `private`. | Hanya berlaku kalau handler sendiri memasang `public` atau `s-maxage`. | Tidak ada. |
| `{{._csrf}}` sekarang nilai yang bisa dicetak, bukan `string`. | `{{eq ._csrf "..."}}` di template tidak jalan lagi. | Pakai `{{csrf_token .}}`. |
| Tabel baru `panel_settings` (lewat `panel.RegisterMigrations()`). | `arves migrate:status` menampilkan satu migrasi belum jalan. | `arves migrate`. |
| Fitur baru opsional: `arves time:utc`, `Schema.HasTable`, `panel.ImageInput`/`FileInput`, `panel.Settings`, `c.StoreUpload`, `web.PeekSession`. | Tidak ada sampai dipakai. | Lihat README. App yang punya perintah sendiri bernama `time:utc` tetap memakai miliknya. |

## Keamanan akun (Desember 2026, putaran 7)

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| `auth.Hash` mengembalikan `auth.ErrPasswordTooLong` untuk password lebih dari 72 byte. | Sebelumnya juga gagal, dengan error dari bcrypt. | Pakai `maxbytes=72` di formulir password baru. |
| `arves make:auth` mendaftarkan tabel `user_sessions`, memasang `auth.Track`, dan reset password mengeluarkan semua perangkat. | Hanya app baru. | App lama: `auth.RegisterMigrations()`, `arves migrate`, `auth.Track(app.DB)` di grup halaman login, lalu `auth.LogoutEverywhere` di reset password. |
| `make:auth` mengirim email lewat `app.MailLater`. | Hanya app baru. Dengan `QUEUE_DRIVER=database`, email keluar lewat `arves queue:work`. | App lama: ganti `app.Mailer.Send` dengan `app.MailLater`. |
| Fitur baru opsional: `auth.Active`, `app.MailLater`, aturan `maxbytes`, 2FA siap pakai (`auth.TwoFactorOn`, tabel `user_two_factors` lewat `auth.RegisterTwoFactorMigrations()`). | Tidak ada sampai dipakai. | Lihat README. |

## Bind JSON, aksi Panel, login dan sesi (Desember 2026, putaran 11)

Langkah untuk app lama: naikkan versi, jalankan `arves migrate`, lalu cek dua baris pertama di tabel ini.

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| **Memutus:** `c.Bind`/`c.Validate` dari JSON hanya mengisi field yang punya nama di tag `form` atau `json`, di semua kedalaman. Sebelumnya hanya formulir yang begitu. | Field tanpa tag yang selama ini terisi lewat nama Go-nya (`{"Name": ...}`) sekarang kosong. Field dengan tag `form` saja sekarang terisi lewat nama tag itu. | Tambahkan tag `json` di struct input. |
| **Memutus:** request (JSON dan formulir) tidak pernah mengisi `database.Model`, `SoftDeletes`, `BelongsToTenant`, dan field dengan `db:"id"`, `db:"tenant_id"`, `db:"created_at"`, `db:"updated_at"`, `db:"deleted_at"`. | Endpoint yang mem-bind langsung ke model dan mengandalkan `id` dari isi request. | Ambil id dari URL, atau tulis di struct input tanpa tag `db`. |
| App dengan database mencatat perangkat yang login (`user_sessions`), tanpa `auth.Track`. | Satu migrasi baru kalau belum punya tabelnya, satu query kecil per request pengguna yang login, dan salinan cookie mati setelah logout. Sesi yang sudah ada tetap masuk. | `arves migrate`, dan jadwalkan `auth.PruneDevices`. Tidak mau? `foundation.Options{Untracked: true}`. |
| `auth.Track(db)` dengan database selain `app.DB`. | Perangkat dicari di dua database, dan pengguna bisa keluar sendiri. | `foundation.Options{Untracked: true}`. |
| Hapus banyak, pulihkan dan hapus permanen di Panel mengikuti `Resource.Scope`; `Scope` yang memakai `OrWhere` dibaca sebagai satu kelompok. | Data di luar `Scope` dijawab 404 dan tidak berubah. | Tidak ada. |
| Panel menulis satu peringatan di log untuk aksi tanpa aturan izin. | Perilaku izin tidak berubah. | Definisikan aturannya, atau `panel.Config{Strict: true}` untuk menolak. |
| `arves make:auth` membatasi password salah per akun (`auth.NewGuard`) dan konfirmasi password per pengguna. | Hanya app baru. | App lama: pasang di controller login seperti contoh di README. |
| Fitur baru opsional: `auth.NewGuard`, `middleware.MemoryRateStore`, `middleware.RateClearer`, `Query.Grouped`, `DB.Primary`, `panel.Config.Strict`. | Tidak ada sampai dipakai. | Lihat README. |

## Fitur untuk situs dan webhook (Desember 2026, putaran 8)

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| Koneksi PostgreSQL, MySQL dan MariaDB memakai zona waktu UTC. | Jam yang diisi database sendiri (`CURRENT_TIMESTAMP`, trigger) sekarang UTC, sama dengan jam dari app. Kolom MySQL bertipe `TIMESTAMP` buatan app lama dibaca dalam UTC; kolom dari migrasi ARVES GO (`DATETIME`) tidak berubah. | Untuk tetap memakai zona lama, tulis `timezone=Asia/Jakarta` (PostgreSQL) atau `time_zone=%27%2B07%3A00%27` (MySQL) di `DB_DSN`. |
| `?` di `DB.Exec` dan `DB.Query` diganti tanda milik database. | SQL mentah yang memakai `?` sebagai operator JSON PostgreSQL bersama nilai. | Pakai `$1` untuk nilainya; SQL yang memuat `$1` tidak diubah. |
| Helper `date` dan `datetime` memakai nama bulan Indonesia saat `APP_LANG=id`. | "Aug" menjadi "Agu", "Dec" menjadi "Des". | Tidak ada. |
| Fitur baru opsional: `app.Stateless`, `app.Wrap`, `app.OnStop`, `app.ScheduleInWeb`, `Router.File`, `middleware.TrimSlash`/`OneHost`/`Compress`/`AllowCSP`, `storage.Local.Public`, `htmlclean`, `cache.NewGroup`, `seo.JSONLD`/`Breadcrumbs`/`RSS`/`Slug`, `Sum`/`Avg`/`Min`/`Max`/`CountBy`/`Increment`, `database.Taken`, `HasColumn`/`HasIndex`, aturan `slug`, `foundation.AskPassword`. | Tidak ada sampai dipakai. | Lihat README. |

## ARVES Panel (Desember 2026, putaran 9)

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| Kartu "Aktivitas terbaru" di dasbor hanya tampil dengan `Activity: true`. | Dasbor tanpa log aktivitas lebih ringkas. | Tidak ada. |
| **Perbaikan rupiah:** `MoneyInput` di kolom desimal (`float64`) menyimpan `125.000` sebagai 125000. | Sebelumnya tersimpan 125. | Periksa harga yang pernah diisi dengan titik lewat panel di kolom desimal. |
| Batas `Min`/`Max` dan pecahan `NumberInput` dihitung dari angka yang disimpan; pecahan di kolom bilangan bulat ditolak. | Sebelumnya `1.5` diperiksa sebagai 15. | Tidak ada. |
| Kolom `panel.Date` memakai `APP_TIMEZONE`, dan angka desimal besar tidak lagi tampil sebagai `1e+06`. | Sebelumnya waktu malam hari di Indonesia tampil sebagai tanggal kemarin. | Tidak ada. |
| `Router.Group` dengan awalan yang sama boleh dipakai lebih dari sekali, masing-masing dengan middleware sendiri. | Sebelumnya app berhenti saat start. | Tidak ada. |
| Isian teks panjang disimpan dengan baris baru `\n`, bukan `\r\n`. | Hanya data yang disimpan setelah upgrade. | Tidak ada. |
| Fitur baru opsional: `SlugInput`, `URLInput`, `Unique`, `Rule`, `Default`, `Section`, `Rows`, `DeleteOld`, `Check`, `CanDelete`, `OrderBy`, `ViewURL`, `Format`, `Computed`, `Changed`, `Account` (dengan batas password salah per pengguna), `Notices`, `LogoutPath`, `Home`, `AddLink`, `Menu`, `DateInput().Local()`, `MountOn`, `Settings.Load`/`Store`/`Check`, `auth.Tracked`. | Tidak ada sampai dipakai. | Lihat README. |

## Paket `payment` dihapus

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| Paket `payment` (Tripay, Midtrans, iPaymu) tidak lagi bagian dari ARVES GO, dan `arves install payment` sudah tidak ada. | App yang sudah memasangnya tetap bisa di-build selama versinya di `go.mod` tidak dinaikkan, tetapi paket itu tidak mendapat perbaikan lagi. | Salin kode paketnya (dari versi yang ada di `go.mod`) ke aplikasi, ganti alamat `import`-nya, lalu hapus baris paket itu dari `go.mod` dan `payment.Register` dari `app/providers/providers.go`. |

## Paket pembayaran dan WhatsApp (Desember 2026, putaran 10)

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| Paket baru `payment` (Tripay, Midtrans, iPaymu) dan `wagateway` (wa-gateway sendiri). | Tidak ada sampai dipasang. | `arves install payment` atau `arves install wagateway`. |
| `wagateway.Phone`: nomor yang diawali `+` atau `00` dikirim apa adanya (nomor luar negeri); nomor lain tetap dianggap nomor Indonesia. | Sebelumnya `+60...` terkirim sebagai `6260...`. | Perbarui paket `wagateway`. |

## /health bawaan dan port dari panel hosting

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| Setiap app punya `GET /health`, jawabannya sama dengan `/healthz` dan `/livez`. | App yang sudah punya rute `GET /health` sendiri tetap memakai miliknya. App dengan rute seperti `/{slug}`: halaman berslug `health` tertutup rute ini. | Jangan pakai `health` sebagai slug halaman. |
| `/health` dan `/livez` tetap menjawab 200 saat `arves down`, seperti `/healthz`. | Pemantau tidak lagi me-restart app yang sedang dalam perawatan. | Tidak ada. |
| `PORT` dipakai lebih dulu daripada `APP_PORT`. | Panel seperti ARVEDEPLOY memberi port sendiri lewat `PORT`. Sebelumnya app tetap membuka `APP_PORT`, jadi health check gagal walau rutenya ada. Hanya terasa di server yang mengisi `PORT`. | Kalau `PORT` di servermu berisi hal lain, kosongkan. Baris `APP_PORT=${PORT}` di Environment panel boleh dihapus. |

## Database dari panel hosting

| Perubahan | Dampak | Yang perlu dilakukan |
|---|---|---|
| `DATABASE_URL` dipakai kalau `DB_DSN` kosong. Jenis database diambil dari awalannya (`postgres`, `mysql`, `mariadb`, `sqlite`, `sqlserver`). | App yang selama ini jalan tanpa database, tetapi servernya mengisi `DATABASE_URL`, sekarang membuka database itu saat start. | Hapus `DATABASE_URL` kalau bukan untuk app ini. |
| `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, `DB_PASSWORD` dipakai kalau `DB_DSN` kosong dan `DB_CONNECTION` berisi mysql, mariadb atau postgres. | Sebelumnya app berhenti dengan ARV-CFG-001. | Tidak ada. |
| `DATABASE_URL` yang tidak cocok dengan `DB_CONNECTION` (ARV-DB-022) atau tidak bisa dibaca (ARV-DB-021) menghentikan app saat start. | Pesannya tidak pernah menampilkan isi URL. | Kosongkan `DB_CONNECTION`, atau isi `DB_DSN`. |
