# AGENTS.md

Panduan untuk agen AI dan kontributor yang mengubah repo ARVES GO.

## Aturan
- Bahasa kode sederhana: nama jelas, fungsi pendek, komentar menjelaskan maksud.
- Setiap error untuk pengguna memakai `errs.New("ARV-...")` dengan entri di `errs/catalog.go` (EN dan ID, maksimal 3 baris).
- Setiap perubahan ikut memperbarui README dan dokumen terkait.
- Jalankan `make check` (gofmt, vet, test -race) sebelum commit. Ubah stub CLI? `make newapp` membangun app baru dari checkout ini.
- Dependensi baru hanya jika benar-benar perlu. Inti saat ini: chi, godotenv dan golang.org/x/crypto (bcrypt); `picture` memakai golang.org/x/image dan deepteams/webp, hanya ikut di app yang mengimpornya. Driver database dipasang oleh aplikasi; modernc.org/sqlite hanya dipakai tes.
- Nilai query selalu lewat parameter `?`; nama kolom wajib lolos `validIdent`.
- Perbaikan keamanan atau bug wajib punya tes yang gagal di kode lama. Laporan audit: docs/audit-2026-12.md.
- Jangan menulis atribusi alat AI di commit, branch, atau PR.

## Peta paket
- `config` baca dan cek `.env`.
- `errs` format error 3 baris dan katalog kode.
- `web` Context, Handler, Kernel (penanganan error dan panic).
- `router` rute bernama di atas chi.
- `view` layout, komponen, helper template; `view/navigate.go` + `view/assets` = `{{arves_navigate}}` (pindah halaman tanpa muat ulang, docs/navigasi.md). Jaga aturannya: ragu berarti muat penuh, form POST tidak pernah diambil alih. Tidak ada tes browser di CI, jadi ubah `navigate.js` wajib dicoba di browser asli.
- `middleware` request id, log, header keamanan, batas body, CORS.
- `foundation` merakit app dan menjalankan server.
- `database` koneksi, dialek, query builder `For[T]`, relasi, soft delete, CRUD massal, `Bulk`, detektor N+1.
- `database/migrate` skema tabel, runner migrasi, `HasTable`, dan `ConvertToUTC` (`arves time:utc`; tesnya `database/utc_test.go` supaya jalan di semua database CI).
- `database/seed` seeder dan factory.
- `cmd/arves` CLI: `new`, `serve`, `make:*`, `key:generate`; perintah database diteruskan ke app (`go run . migrate`). Template proyek ada di `cmd/arves/stubs` dengan pembatas `[[ ]]`.
- `foundation/console.go` perintah app: serve, migrate, migrate:rollback, migrate:status, db:seed, route:list.
- `secure` enkripsi AES-GCM, tanda tangan HMAC, link bertanda tangan, rotasi kunci, kolom `Encrypted`.
- `validate` aturan tag `validate:"..."`, pesan EN/ID.
- `web/session.go` sesi cookie terenkripsi dan CSRF (cookie pengunjung baru hanya dikirim kalau perlu: kode framework yang cuma membaca wajib memakai `PeekSession`, bukan `SessionFrom`/`c.Session()`); `web/bind.go` Bind dan Validate; `web/bindjson.go` isi JSON disaring dengan daftar field yang sama seperti form (jalur bind baru wajib memakai `formName`/`jsonFields`, tes `web/bind_json_test.go`); `web/upload.go` upload aman.
- `safehttp` klien HTTP anti SSRF.
- `security/` tes serangan; setiap celah baru wajib dapat tes di sini.
- `auth` login sesi, token API, izin (gate), 2FA TOTP.
- `cache` (memori, Redis), `seo`, `mail`, `queue`, `schedule`, `realtime` (SSE, WebSocket, channel privat/presence, Redis), `storage` (lokal, S3), `notify` (email, database, webhook; paket lain mendaftar lewat `notify.Extend`), `backup`, `lang`, `redis` (klien kecil tanpa library).
- `packages/telegram`, `packages/whatsapp`, `packages/fcm`, `packages/wagateway`, `packages/payment`: paket resmi di luar inti, masing-masing modul Go sendiri (go.mod sendiri, `replace` ke `../..` hanya untuk kerja lokal), dipasang dengan `arves install telegram|whatsapp|fcm|wagateway|payment` (daftar nama pendek di `official` di `cmd/arves/packages.go`). `go test ./...` di root tidak menjalankan tesnya; job CI "official packages" yang menjalankan. Paket butuh fitur inti baru? Push perubahan inti dulu, lalu naikkan `require` di go.mod paket ke versi commit itu (`go get github.com/Ardiputra614/arves-go@<commit>`), karena app yang memasang paket tidak memakai `replace`.
- Standar API (rute terbuka, umur token, blokir otomatis): `router/endpoints.go`, `middleware/autoblock.go`, docs/keamanan.md.
- `internal/docsgen` membuat llms.txt, llms-full.txt, dan situs HTML (`go run ./internal/docsgen -site _site`, renderer Markdown kecil di `markdown.go` yang meng-escape semua teks; alat untuk repo ini saja, tidak masuk app, jadi gosec melewati folder `internal`). Halaman baru di docs/*.md otomatis masuk situs dan llms. Tes ke layanan asli: lihat docs/uji-layanan.md; tesnya bernama `TestLive`/`TestS3Live`/`TestWebhookLive` dan dilewati tanpa variabel.
- Ubah README, AGENTS.md atau docs/? Jalankan `go run ./internal/docsgen`, kalau tidak tes gagal.
- Klien JS realtime ada di `cmd/arves/stubs/web/arves.js.tmpl`, salinannya di `examples/katalog/public/js/arves.js` harus sama persis (dites).
- `tenant` membaca tenant (subdomain/header), `Middleware` menolak `allow` nil (publik: `tenant.Public`), `tenant.Key`/`tenant.Path`; token tenant ditegakkan lewat `web.Guard` (`web/guard.go`); `database/tenantsql.go` SQL mentah bertanda `{tenant}`; `database/tenant.go` `BelongsToTenant`/`BelongsToTenantKey`, `scoped`, `stampTenant` dan jejak audit `OnCrossTenant`. Setiap jalur query baru (baca, tulis, relasi, cascade) wajib lewat `q.scoped(ctx, "aksi")` (atau `auditCross` untuk insert/save) dan dapat tes di `database/tenant_test.go` atau `tenant_hardening_test.go`. `cache.ForTenant`, `storage.ForTenant`, `realtime.InTenant` untuk data tenant di luar database. Payload queue selalu dibungkus amplop (`queue/queue.go` encode/decode).
- `auth/scopes.go` scope token API, `RequireScopes`, `ResourceScopes`, `RateKey`, migrasi `AddTokenScopes`; `auth/devices.go` `TrackDefault` (dipasang foundation), `Track`/`TrackWith`, `RotateSession`; `auth/guard.go` batas password salah per akun; `Login`/`Logout` memakai tracking dari context.
- `middleware/ratelimit.go` `RateLimitWith`, `RedisRateStore` (skrip Lua); `middleware/metrics.go` metrics tanpa label path; `foundation/health.go` `/health`, `/healthz`, `/livez`, `/readyz`, `HealthCheck`.
- `realtime/presence.go` presence Redis (field per server+user, heartbeat, skrip Lua). `backup/mysql.go` restore staging MySQL/MariaDB.
- `storage.Local` membuka folder dengan `os.Root` di setiap operasi; jangan kembali ke `filepath.Join` biasa.
- `foundation/stateless.go` rute tanpa sesi dan CSRF (webhook, API publik); `foundation/app.go` `Wrap`, `OnStop`, `ScheduleInWeb`; `foundation/password.go` `AskPassword`.
- `middleware/site.go` `TrimSlash`, `OneHost`, `Compress`; `middleware/csp.go` `AllowCSP`. Pengalihan apa pun wajib tetap di situs sendiri (tes di `middleware/site_test.go`).
- `picture` memperkecil upload jadi WebP (`deepteams/webp`, murni Go; jangan ganti dengan pustaka yang memuat `libwebp` dinamis, karena binary tidak lagi statis).
- `htmlclean` pembersih HTML editor dengan daftar izin; tambah tag hanya kalau tidak bisa menjalankan script. `storage/public.go` menyajikan upload; `cache/group.go` hapus per kelompok; `seo/content.go` JSON-LD, RSS, slug; `database/aggregate.go`, `database/unique.go`, `database/utcsession.go`.
- `tests/` tes gabungan layanan.
- `arvestest` klien tes dengan cookie dan CSRF otomatis, `RefreshDatabase`.
- `cmd/arves/tools.go` check, doctor, build, context, make:doc, install react|vue.
- `docs/deploy.md` panduan deploy.
- Tes database ke server asli: `ARVES_TEST_DB` dan `ARVES_TEST_DSN`.
- `panel` ARVES Panel: `Resource[T]`, kolom, form, filter, dasbor, log aktivitas; setiap baca dan aksi atas data yang sudah ada wajib lewat `r.query()`/`r.find` supaya tetap di dalam `Scope` (tes `panel/scope_test.go`); tampilan di `panel/views`, CSS/JS di `panel/assets` (tanpa CDN, tanpa style/script inline karena CSP).
- `cmd/arves/packages.go` install/remove paket, make:package, make:resource; app memasang paket di `app/providers/providers.go`.
- `examples/saas` contoh API multi-tenant (tenant + keanggotaan, scope token, LockAccount) dengan tes;
- `examples/halo` contoh terkecil; `examples/katalog` contoh nyata lengkap (web, panel, API bulk, realtime, jadwal) dengan tes di `katalog_test.go`. Ubah framework? Pastikan tes katalog tetap lulus.

## Progres
- Tahap 1 (inti web): selesai, PR #1.
- Tahap 2 (database): selesai, PR #2.
- Tahap 3 (CLI): selesai, PR #3.
- Tahap 4 (form dan keamanan): selesai, PR #4.
- Tahap 5 (auth dan layanan): selesai, PR #5.
- Tahap 6 (alat, tes dan deploy): selesai, PR #6.
- Tahap 7 (paket dan ARVES Panel): selesai, PR #7.
- Tahap 8 (contoh nyata): selesai, PR #8.
- Tahap 9 (pelengkap): selesai, PR #9.
- Tahap 10 (CLI lengkap): selesai, PR #10.
- Tahap 11 (auth lengkap, paket `oauth`): selesai, PR #11.
- Tahap 12 (paket `api`: resource, Deprecated, OpenAPI; router mencatat semua rute): selesai, PR #12. Kode CLI baru di `cmd/arves/maint.go`, perintah app baru di `foundation/console.go`.
- Tahap 13 (Tailwind tanpa Node): selesai, PR #13. Kode di `cmd/arves/tailwind.go`. Naik versi Tailwind: ubah `tailwindVersion`, kosongkan `tailwindSums`, jalankan job CI "tailwind css" (ARVES_TAILWIND_NET=1), salin baris `PIN` dari log.
- Tahap 14 (realtime privat/presence, Redis, arves.js, notifikasi Telegram/WhatsApp/webhook, S3, llms.txt): selesai, PR #14. Tes Redis butuh `REDIS_ADDR` (CI memasang Redis).
- Tahap 15 (Telegram dan WhatsApp jadi paket terpisah, `notify.Extend`/`Via`/`Text`/`PostJSON`, ARV-NTF-001): selesai, PR #15.
- Tahap 16 (situs dokumentasi GitHub Pages, docs/uji-layanan.md, tes ke layanan asli, job CI s3 (minio) dan docs site, `S3.CreateBucket`): selesai, PR #16.
- Audit Desember 2026 (P0/P1 keamanan dan ketahanan, paket `tenant`, job CI govulncheck): PR #17 (`audit-1-keamanan`), laporan di docs/audit-2026-12.md.
- Audit tahap 2 (2FA tidak bisa dipakai ulang, `auth.RevokeTokens`, storage lokal lewat `os.Root`, 413 untuk multipart): PR #18 (`audit-2-keamanan`).
- Audit tahap 3 (kunci scheduler `Locker`/`DatabaseLock`/`RedisLock`, `OnOneServer`, `LockFor`, shutdown dan panic di scheduler): PR #19 (`audit-3-queue`). Tes kunci database ada di `database/schedulelock_test.go` supaya jalan di semua database CI.
- `arves new <nama> [--module path]`: proyek baru memakai nama milik user di folder, module, import, `APP_NAME`, judul dan README; framework hanya dependency. Jangan menulis nama ARVES GO di halaman yang dilihat pengunjung app. Tes: `TestNewProjectUsesItsOwnName`.
- Putaran 11 (Bind JSON, `Scope` Panel, batas login per akun, sesi bisa dicabut sebagai bawaan): branch `putaran-11-temuan-audit`, perubahan perilaku di docs/upgrade.md.
- Putaran 10 paket `payment` (Tripay, Midtrans, iPaymu) dan `wagateway`: branch `putaran-10-pembayaran`, di atas putaran 9. Gateway baru wajib memeriksa tanda tangan di `Notice` dan mengambil status hanya dari `Status`; jangan percaya isi notifikasi (tes `TestWebhook`, `TestNoticeSignatures`).
- Putaran 9 ARVES Panel (aturan per data, halaman akun dan 2FA, `Scope` di semua aksi): branch `putaran-9-panel`, di atas putaran 8. Aksi panel baru wajib lewat `r.query()`/`r.find` supaya tetap di dalam `Scope` (tes `TestPanelActionsStayInScope`).
- Putaran 8 fitur untuk situs dan webhook (lihat docs/upgrade.md): branch `putaran-8-fitur-app`, di atas putaran 7.
- Putaran 7 keamanan akun (`auth.Active`, `app.MailLater` di `foundation/mail.go`, aturan `maxbytes`, `make:auth` memasang `auth.Track`, 2FA siap pakai di `auth/twofactor.go`): branch `putaran-7-akun`, laporan di docs/audit-2026-12.md bagian Putaran 7.
- Putaran 6 production hardening (isolasi tenant queue/cache/storage/realtime, `WhereRaw` dijaga, audit lintas tenant, scope token, sesi bisa dicabut, rate limit dan presence Redis, restore MySQL staging, health/metrics, cek config): branch `improve/production-hardening`, laporan di docs/audit-2026-12.md bagian Putaran 6, ringkasan docs/production-hardening.md.
- Putaran 5 produksi (`middleware.IsHTTPS`, cookie maintenance `Secure` di belakang proxy): PR #24.
- Putaran 4 produksi (angka di Bind dan panel menolak overflow/NaN/Inf, password PostgreSQL lewat PGPASSWORD, tes backup asli `backup/live_test.go`, restore PostgreSQL klien lebih baru lewat psql, `--column-statistics=0` untuk MariaDB): PR #23 (`audit-7-produksi`).
- Putaran 3 produksi (`TrustProxies`/`TRUSTED_PROXIES`, SSRF NAT64/6to4, panic OnMessage, hub channel kosong, batas parameter SQL Server 2000): PR #22. Kode baru yang memakai IP pengunjung wajib lewat `middleware.ClientIP`.
- Putaran 2 produksi (cache memori dibatasi, timeout SMTP, idle WebSocket, SSE, sesi besar, `WhereContains`, retry Redis, queue penuh): PR #21. Pencarian teks selalu lewat `WhereContains`, jangan `LIKE` dengan backslash.
- Audit tahap 4 (Makefile, benchmark terpisah, CI membangun app baru, docs arsitektur/keamanan/performa/upgrade): PR #20 (`audit-4-cli`). Benchmark tidak boleh dijalankan sebagai tes; tulis angka RAM hanya dari pengukuran nyata.
