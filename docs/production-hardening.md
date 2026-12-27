# Production hardening

Ringkasan pengaturan dan pemeriksaan untuk menjalankan app ARVES GO di production, dari putaran hardening Desember 2026 (branch `improve/production-hardening`). Detail per fitur ada di halaman masing-masing.

## Konfigurasi yang dicek saat start

App tidak mau start di `APP_ENV=production` kalau:

| Kondisi | Kode |
|---|---|
| `APP_KEY` kosong | ARV-CFG-001 |
| `APP_KEY` kurang dari 32 byte atau hanya beberapa karakter berulang (`aaaa...`, `abab...`) | ARV-CFG-007 |
| `APP_KEY` atau `APP_PREVIOUS_KEYS` tidak bisa dibaca | ARV-CFG-006 |
| `APP_DEBUG=true` tanpa `APP_DEBUG_IN_PRODUCTION=true` | ARV-CFG-008 |

Yang sudah benar dan dicek ulang (VERIFIED):
- Cookie sesi `Secure`, `HttpOnly`, `SameSite=Lax` di production; di belakang proxy TLS, `middleware.IsHTTPS` percaya `X-Forwarded-Proto` hanya dari `TRUSTED_PROXIES`.
- CORS `"*"` tidak pernah mengirim credentials.
- Pool database dibatasi (bawaan 10 terbuka, 5 menganggur).
- Timeout server HTTP: header 10 detik, baca 30, tulis 60, idle 120; shutdown menunggu request selesai sampai 10 detik, stream realtime ditutup lebih dulu, koneksi database ditutup.
- Batas body 10 MB bawaan (`Options.BodyLimit`), upload melebihi batas dijawab 413.
- Jawaban error tidak menampilkan stack trace saat `APP_DEBUG=false`.
- Log request hanya mencatat path (tanpa query string); token API tidak pernah masuk log; error koneksi database tidak memuat password dari `DB_DSN` atau `DATABASE_URL` (dites untuk PostgreSQL, MySQL dan MariaDB).

## Health, readiness dan liveness

| Rute | Arti | Menyentuh database? |
|---|---|---|
| `/health`, `/healthz`, `/livez` | proses hidup dan menjawab, juga saat `arves down` | tidak |
| `/readyz` | siap menerima trafik: semua pemeriksaan lulus | ya |

`/readyz` menjalankan semua pemeriksaan bersamaan, masing-masing paling lama 2 detik, dan menjawab:

```json
{"status":"ok","checks":{"database":"ok","redis":"ok"}}
```

atau 503 dengan `"fail"` pada pemeriksaan yang gagal. Isi error tidak pernah ditampilkan, hanya dicatat di log. Saat server mulai berhenti, `/readyz` menjawab 503 `"stopping"` supaya load balancer berhenti mengirim trafik.

`database` ditambahkan otomatis kalau `DB_CONNECTION` diisi. Tambahkan yang lain:

```go
app.HealthCheck("redis", redisClient.Ping)
app.HealthCheck("queue", app.Queue.(*queue.Database).Check(10*time.Minute)) // job menunggu > 10 menit
app.HealthCheck("scheduler", app.Schedule.Check(3*time.Minute))             // hanya di proses schedule:work
```

Queue memori punya `(*queue.Memory).Check` (gagal kalau antrean lebih dari 90% penuh).

## Metrics (opsional)

Mati secara bawaan dan bukan dependensi. Nyalakan dengan `METRICS_ENABLED=true`; app menyajikan `/metrics` dalam format teks Prometheus:

- `arves_http_requests_total{method,code}` (kelas status 2xx/4xx/5xx, tanpa path, jadi jumlah label tetap)
- `arves_http_errors_total`, `arves_http_request_duration_seconds` (histogram), `arves_http_in_flight`
- `arves_goroutines`, `arves_heap_bytes`, `arves_uptime_seconds`

Isi `METRICS_TOKEN` untuk meminta `Authorization: Bearer <token>`. Di production token wajib: tanpa token `/metrics` tidak dipasang. Di luar production, tanpa token hanya request langsung dari mesin itu sendiri (loopback, tanpa header proxy) yang dilayani; yang lain mendapat 404. Biaya sekitar 0,24 µs per request.

## Structured logging dan request id

Log JSON otomatis di production, satu baris per request dengan `request_id` (header `X-Request-ID`). Pakai `c.Logger()` di handler supaya baris log membawa request id.

## Checklist deploy

1. `arves key:generate`, `APP_ENV=production`, `APP_DEBUG=false`.
2. `TRUSTED_PROXIES` sesuai proxy (Nginx/Caddy/load balancer).
3. Arahkan health check load balancer ke `/readyz`, liveness container ke `/livez`.
4. Banyak instance: `QUEUE_DRIVER=database`, `schedule.DatabaseLock` atau `RedisLock`, `hub.UseRedis`, `middleware.RedisRateStore`, `auth.GuardOptions{Store: ...}` untuk batas login per akun. Sesi yang bisa dicabut sudah berlaku di semua server.
5. Multi-tenant: lihat [multi-tenant-security.md](multi-tenant-security.md).
6. Backup terjadwal dan uji restore di salinan: [backup-restore.md](backup-restore.md).
7. `arves check` sebelum rilis.

Halaman terkait: [api-token-scopes.md](api-token-scopes.md), [session-management.md](session-management.md), [distributed-rate-limit.md](distributed-rate-limit.md), [realtime-presence.md](realtime-presence.md), [performa.md](performa.md), [upgrade.md](upgrade.md).
