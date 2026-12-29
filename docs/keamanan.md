# Checklist keamanan

Daftar periksa sebelum aplikasi ARVES GO naik ke production. `arves check` memeriksa sebagian besar otomatis.

## Pengaturan

- [ ] `APP_ENV=production`, `APP_DEBUG=false`. Kalau debug menyala di production, app mencatat peringatan saat start dan `arves check` melapor ERROR.
- [ ] `APP_KEY` diisi dari `arves key:generate`, sama di semua server, tidak masuk git. Rotasi lewat `APP_PREVIOUS_KEYS`.
- [ ] `.env` tidak di-commit (`arves check` memeriksanya).
- [ ] Koneksi database jarak jauh memakai TLS (`sslmode=require` atau setara).
- [ ] Jalankan `arves check` dan pastikan tidak ada baris ERROR; CI menjalankan `govulncheck` dan `gosec`.

## Request dan sesi

- [ ] Cookie sesi otomatis `HttpOnly`, `SameSite=Lax`, dan `Secure` di production. Pasang HTTPS di depan app.
- [ ] Semua form POST memakai `{{csrf_field .}}`; CSRF dicek otomatis.
- [ ] Sesi diganti saat login (`auth.Login`) dan logout.
- [ ] Batas body bawaan 10 MB (`foundation.Options{BodyLimit: ...}`); lebih dari itu dijawab 413.
- [ ] Rute login, daftar dan lupa password diberi `middleware.RateLimit`. Batas ini per server; untuk batas bersama pakai `middleware.RedisRateStore`.
- [ ] Login dan konfirmasi password juga dibatasi per akun dengan `auth.NewGuard` (sudah ada di `make:auth`), karena batas per IP bisa dihindari dengan banyak alamat.
- [ ] CORS: tulis origin satu per satu kalau butuh cookie. `"*"` tidak pernah mengirim credentials.

## Login dan akses

- [ ] Password memakai `auth.Hash` (bcrypt), dan formulir password baru memakai `maxbytes=72`.
- [ ] Akun admin memakai 2FA (`auth.TwoFactorOn`, `auth.CheckTwoFactor`, lihat README).
- [ ] Pengguna yang bisa diblokir dijaga dengan `auth.Active`, supaya langsung keluar saat dinonaktifkan.
- [ ] Email lupa password dikirim lewat `app.MailLater`, supaya lama jawaban tidak menunjukkan email yang terdaftar.
- [ ] 2FA memakai `auth.VerifyTOTPStep` dan menyimpan langkah terakhir, supaya kode tidak bisa dipakai ulang.
- [ ] Saat password diganti: `auth.RevokeTokens` dan `auth.LogoutEverywhere` (keduanya sudah ada di `make:auth`). Tabel `user_sessions` harus ada (`arves migrate`); kalau belum, log menulis peringatan.
- [ ] Izin dicek di handler atau gate, bukan hanya disembunyikan di tampilan.
- [ ] Panel dengan pengguna yang haknya berbeda memakai `panel.Config{Strict: true}`, atau log tidak lagi menyebut aksi tanpa aturan.
- [ ] Redirect setelah login memakai `auth.Intended`, yang hanya menerima path di situs sendiri.

## Data

- [ ] Nilai query selalu lewat parameter; jangan menyusun SQL dari input. `WhereRaw` hanya untuk teks tetap. Kotak pencarian memakai `WhereContains`.
- [ ] `c.Bind`/`c.Validate` ke struct form khusus, bukan langsung ke model, supaya pengguna tidak bisa mengisi kolom seperti `is_admin`. Field tanpa tag, `id` dan `tenant_id` sudah ditolak, tetapi tag `json` di model tetap membuka field itu.
- [ ] Aplikasi multi-tenant: model memakai `database.BelongsToTenant`, rute memakai `tenant.Middleware`, cache memakai `tenant.Key`, file memakai `tenant.Path`. `WithoutTenant("alasan")` hanya di halaman admin pusat, dibatasi dengan `GuardCrossTenant`; SQL mentah lewat `TenantQuery`/`TenantExec`; `allow` memeriksa keanggotaan dan status tenant.
- [ ] Data rahasia di kolom `secure.Encrypted`.
- [ ] Backup terjadwal, dan restore pernah dicoba di server uji (`arves backup:verify`).

## File

- [ ] Upload lewat `c.SaveUpload` dengan `Types` dan `MaxSize`. HTML, SVG, XML dan file kosong selalu ditolak; nama file selalu acak.
- [ ] Folder upload di luar `public/`, atau disajikan lewat handler yang mengecek izin.
- [ ] `storage.Local` menolak nama yang keluar folder, termasuk lewat symlink.

## HTTP keluar dan realtime

- [ ] Panggilan ke URL dari pengguna memakai `safehttp` (menolak alamat internal; jawaban dibatasi 10 MB). Alamat internal yang memang perlu ditulis di `safehttp.Options.AllowHosts`.
- [ ] Webhook ke alamat milik pelanggan memakai `notify.CustomerWebhook`, bukan `notify.Webhook`.
- [ ] Provider OAuth buatan sendiri: `TokenURL` dan `UserURL` https, dan hostnya sama dengan `AuthURL` atau ada di `AllowHosts`.
- [ ] Webhook pembayaran menanyakan status asli ke gateway, dan hanya bertindak pada status lunas yang nominalnya cocok, sekali saja (atomik).
- [ ] WebSocket hanya menerima origin situs sendiri atau `Origins` yang ditulis; channel privat dicek izinnya; channel tenant dinamai `tenant.<id>.*` dan `Hub.MaxPerClient` sesuai kebutuhan.

## Backup dan production

- [ ] Backup dienkripsi dan disalin ke luar server ([backup-restore.md](backup-restore.md)).
- [ ] `METRICS_TOKEN` diisi kalau metrics dinyalakan; `TRUSTED_PROXIES` hanya proxy sendiri.
- [ ] `APP_PREVIOUS_KEYS` kosong setelah rotasi selesai.

## Log

- [ ] Log request hanya berisi path, tanpa query string. Jangan menulis password atau token ke log sendiri.

## Standar API

Tiga lapis, semuanya bawaan, tanpa layanan berbayar.

1. **Tahu semua endpoint.** `arves route:list --open` menampilkan semua yang bisa dibuka tanpa login, termasuk yang ditambahkan `Static`, `Mount` dan `Stateless`. Sebelum rilis, setiap baris di situ harus memang publik, atau memeriksa sendiri (webhook dengan tanda tangan, rute dengan middleware buatanmu). Yang dikenali hanya `auth.Required`, `auth.Active`, `auth.RequireScopes` dan `auth.ResourceScopes`; pemeriksaan di dalam handler tidak terlihat.
2. **Token berumur pendek dan bisa dicabut.** ARVES GO tidak memakai JWT: token API adalah 32 byte acak, disimpan sebagai hash, dan dicek ke database di setiap request, jadi pencabutan (`RevokeToken`, `RevokeTokenID`, `RevokeTokens`) berlaku saat itu juga. Beri `TTL` saat membuat token dan isi `API_TOKEN_MAX_DAYS`. `arves check` menandai `IssueToken` tanpa umur.
3. **Blokir otomatis.** `AUTOBLOCK_LIMIT=100`: IP yang 100 kali mendapat 401, 403 atau 404 dalam 10 menit dijawab 429 selama 15 menit, dan tercatat di log. Hitungan per server, IP loopback tidak pernah diblokir. Di balik proxy atau CDN, isi `TRUSTED_PROXIES`, kalau tidak semua pengunjung dihitung sebagai satu alamat. Kalau banyak penggunamu berbagi satu IP (kantor, seluler), naikkan angkanya.

Ini bukan pengganti rate limit, `tenant`, atau pemeriksaan izin per data.

## CI dan rantai pasok

Untuk repo framework ini:

- Setiap job hanya punya izin baca; pengecualiannya publish Pages, unggah hasil CodeQL dan tanda tangan rilis.
- Action dipaku ke commit, alat ke versi, image ke digest. `.github/dependabot.yml` mengusulkan pembaruan action dan modul setiap bulan; digest image di `ci.yml` diperbarui dengan tangan.
- `govulncheck`, `gosec`, `gitleaks`, ZAP, dependency review dan CodeQL gagal kalau menemukan sesuatu. Laporannya tersimpan sebagai artifact atau di tab Security.
- ZAP hanya melewatkan alert yang tertulis di `.github/zap-rules.tsv`, beserta alasannya. Menambah baris di sana berarti menerima risikonya.
- `.gitleaksignore` berisi satu nilai contoh publik dari RFC 6455.
- Tag `v*` membuat CLI, daftar isinya (SBOM CycloneDX), `SHA256SUMS` dan provenance. Cek dengan `gh attestation verify <file> --repo Ardiputra614/arves-go`.

App baru dari `arves new` mendapat workflow dengan izin baca, action yang dipaku dan `govulncheck` berversi.

### Diatur di GitHub (tidak bisa lewat kode)

- [ ] Settings > Rules: lindungi `main` (wajib pull request, wajib CI hijau, tolak force push dan hapus branch).
- [ ] Settings > Code security: nyalakan dependency graph, Dependabot alerts dan security updates, secret scanning dengan push protection, private vulnerability reporting.
- [ ] Settings > Actions: token bawaan "read repository contents", dan jangan izinkan Actions membuat atau menyetujui pull request.
- [ ] Akun: 2FA aktif.
