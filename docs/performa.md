# Performa dan pengaturan untuk VPS kecil

ARVES GO tidak butuh Redis atau layanan lain untuk jalan. Satu binary, satu database.

## Bawaan yang sudah hemat

- Pool database: 10 koneksi terbuka, 5 menganggur, koneksi menganggur ditutup setelah 5 menit. Ubah dengan `DB_MAX_OPEN` atau `database.Config{MaxOpen, MaxIdle}`. Untuk SQLite, 1 sampai 4 koneksi sudah cukup.
- Rate limiter tidak memakai goroutine dan memegang paling banyak 100.000 klien. Rate limiter Redis juga tanpa goroutine; kuncinya kedaluwarsa sendiri.
- Metadata model (reflection) dihitung sekali per tipe dan disimpan.
- Hub realtime menghapus channel kosong; presence Redis memakai satu goroutine heartbeat per hub.
- Metrics (opsional) hanya counter atomik dengan label tetap (method dan kelas status), jadi memorinya tidak bertambah.
- Queue memori tidak butuh tabel; queue database hanya mengecek tabel tiap detik saat kosong.
- Template di-parse sekali saat pertama dipakai lalu disimpan (kecuali mode reload saat coding).
- Binary contoh `examples/halo` dicek di CI tetap di bawah 20 MB.

## Benchmark

Benchmark terpisah dari tes dan tidak jalan saat `go test`. Jalankan sendiri di mesin yang tenang:

```bash
make bench
# atau
go test -run '^$' -bench . -benchmem ./foundation ./middleware ./database ./realtime
# dengan Redis untuk benchmark rate limit Redis:
REDIS_ADDR=127.0.0.1:6379 make bench
```

Yang diukur: render halaman dengan layout, jawaban JSON, middleware bawaan, rate limiter (memori, lewat store, lewat Redis), metrics, satu halaman query 20 baris (biasa dan model tenant), ambil satu baris per id, publish realtime ke 100 pendengar, dan subscribe/berhenti. CI hanya menjalankan masing-masing sekali supaya kodenya tetap valid; angka dari CI tidak dipakai.

### Hasil pengukuran

Kondisi: 20 Desember 2026, branch `improve/production-hardening`, Go 1.27.5, linux/amd64, Intel Xeon 2.10 GHz, 4 vCPU, RAM 15 GB, `-count=3`, mesin pengembangan bersama (bukan VPS produksi). SQLite memori untuk database, Redis 7 lokal di mesin yang sama. Angka di bawah adalah median dari tiga kali jalan; satu request handler `httptest` di satu goroutine, jadi throughput per inti kira-kira 1 detik dibagi ns/op.

| Benchmark | ns/op | B/op | allocs/op | Kira-kira per inti |
|---|---|---|---|---|
| PageRender (layout + komponen) | 18.801 | 9.434 | 129 | 53.000/detik |
| JSON | 13.126 | 7.405 | 69 | 76.000/detik |
| DefaultStack (request id, log, header, batas body) | 3.909 | 1.864 | 29 | 255.000/detik |
| RateLimit (memori) | 808 | 624 | 10 | |
| RateLimitWith (store di proses) | 1.255 | 912 | 15 | |
| RateLimitWith (Redis lokal) | 47.114 | 2.120 | 32 | 21.000/detik per koneksi |
| Metrics | 238 | 192 | 4 | |
| QueryPage (20 baris dari 1.000) | 413.132 | 17.006 | 470 | |
| TenantQueryPage (sama, model tenant) | 458.992 | 19.407 | 543 | |
| FirstByID | 11.706 | 2.152 | 59 | |
| HubPublish (100 pendengar) | 19.320 | 48 | 5 | |
| HubSubscribe | 891 | 1.270 | 6 | |

Catatan membaca angka:
- Scope tenant menambah sekitar 11% pada query halaman di SQLite (kondisi `tenant_id` dan argumen tambahan).
- Redis rate limit dibatasi round trip jaringan; di server yang berbeda mesin angkanya lebih besar.
- Belum ada pengukuran RAM proses di VPS sungguhan; ukur di server sendiri dengan `ps` atau `/proc/<pid>/status` sebelum memakai angka apa pun.
- Tidak ada klaim "lebih cepat" dari versi lain: belum ada perbandingan sebelum/sesudah dengan kondisi sama, kecuali yang tertulis di tabel ini.

## Tips

- Tambahkan index untuk kolom di `Where` dan `OrderBy` (`t.String("email").Index()`). `arves explain` menunjukkan rencana query.
- Aktifkan detektor N+1 saat coding dan pakai eager loading (`With("Relasi")`).
- Pakai `Paginate` atau `Limit`, jangan `Get` tanpa batas di tabel besar.
- Cache hasil yang mahal dengan `cache.Remember`; di banyak server pakai Redis.
- Satu server: jalankan `queue:work` dan `schedule:work` di proses yang sama mesinnya. Banyak server: queue database dan `schedule.DatabaseLock`.
- `LOG_FORMAT=json` di production sudah otomatis; log harian (`LOG_CHANNEL=daily`) dibatasi `LOG_DAYS`.
