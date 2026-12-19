# Performa dan pengaturan untuk VPS kecil

ARVES GO tidak butuh Redis atau layanan lain untuk jalan. Satu binary, satu database.

## Bawaan yang sudah hemat

- Pool database: 10 koneksi terbuka, 5 menganggur, koneksi menganggur ditutup setelah 5 menit. Ubah dengan `DB_MAX_OPEN` atau `database.Config{MaxOpen, MaxIdle}`. Untuk SQLite, 1 sampai 4 koneksi sudah cukup.
- Rate limiter tidak memakai goroutine dan memegang paling banyak 100.000 klien.
- Queue memori tidak butuh tabel; queue database hanya mengecek tabel tiap detik saat kosong.
- Template di-parse sekali saat pertama dipakai lalu disimpan (kecuali mode reload saat coding).
- Binary contoh `examples/halo` dicek di CI tetap di bawah 20 MB.

## Benchmark

Benchmark terpisah dari tes dan tidak jalan saat `go test`. Jalankan sendiri di mesin yang tenang:

```bash
make bench
# atau
go test -run '^$' -bench . -benchmem ./foundation ./middleware ./database
```

Yang diukur: render halaman dengan layout, jawaban JSON, middleware bawaan, rate limiter, satu halaman query 20 baris, dan ambil satu baris per id. CI hanya menjalankan masing-masing sekali supaya kodenya tetap valid; angka dari CI tidak dipakai. Belum ada angka pemakaian RAM resmi; ukur di server sendiri dengan `ps` atau `/proc/<pid>/status` sebelum memakai angka apa pun.

## Tips

- Tambahkan index untuk kolom di `Where` dan `OrderBy` (`t.String("email").Index()`). `arves explain` menunjukkan rencana query.
- Aktifkan detektor N+1 saat coding dan pakai eager loading (`With("Relasi")`).
- Pakai `Paginate` atau `Limit`, jangan `Get` tanpa batas di tabel besar.
- Cache hasil yang mahal dengan `cache.Remember`; di banyak server pakai Redis.
- Satu server: jalankan `queue:work` dan `schedule:work` di proses yang sama mesinnya. Banyak server: queue database dan `schedule.DatabaseLock`.
- `LOG_FORMAT=json` di production sudah otomatis; log harian (`LOG_CHANNEL=daily`) dibatasi `LOG_DAYS`.
