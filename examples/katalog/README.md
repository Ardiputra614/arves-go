# Katalog: contoh nyata ARVES GO

App katalog produk lengkap untuk melihat cara semua bagian ARVES GO dipakai bersama.

## Jalankan

```bash
cd examples/katalog
go run . migrate
KATALOG_ADMIN_PASSWORD=ganti-ini go run . db:seed
go run .                  # http://localhost:8080
go run . schedule:work    # tugas terjadwal (backup dan stok)
```

Masuk ke `/admin` dengan `admin@katalog.test` dan password dari `KATALOG_ADMIN_PASSWORD`. Tanpa variabel itu seeder memakai password demo `rahasia123` dan memberi peringatan; jangan dipakai di server.

Bawaan memakai SQLite (`katalog.db`). Untuk PostgreSQL atau MySQL isi `DB_CONNECTION` dan `DB_DSN` di `.env`.

## Isi

| File | Isi |
|---|---|
| `models.go` | `Category` punya banyak `Product`; `Product` memakai soft delete |
| `migrations.go` | tabel users, api_tokens, categories, products (SKU unik untuk data aktif) dan tabel panel |
| `seed.go` | admin, 4 kategori, 17 produk |
| `handlers.go` | rute, halaman publik, login, API, ARVES Panel, jadwal |
| `resources/views` | layout, beranda, halaman produk, login, komponen kartu produk |
| `public/app.css` | tampilan, mode gelap otomatis |
| `katalog_test.go` | tes halaman, login admin, panel dan API massal |

## Fitur yang dipakai

- **SEO:** judul, deskripsi, canonical per halaman, `/sitemap.xml`, `/robots.txt` (menutup semua saat bukan production).
- **Pencarian dan filter:** `?q=` dan `?kategori=`, dengan eager loading kategori supaya tidak ada N+1.
- **Cache:** angka di beranda disimpan 5 menit dan dihapus setelah simpan massal.
- **Login:** rate limit 10 per menit, pesan salah yang sama untuk email dan password, hash palsu supaya waktunya sama.
- **ARVES Panel:** statistik, grafik produk per kategori, produk (cari, filter status, soft delete, ekspor CSV), kategori. Pilihan kategori di form dimuat dari tabel lewat `OptionsFrom`.
- **API:** `GET /api/v1/products?after=ID` (cursor, 50 per halaman) dan `POST /api/v1/products/bulk` dengan token.
- **Realtime:** setiap perubahan tabel products dikirim otomatis (`BroadcastChanges`) lewat SSE di `/realtime?channel=products` dan WebSocket di `/ws?channel=products`.
- **Jadwal:** backup database setiap hari 02:30 ke `storage/backups`, dan produk berstok 0 diberi status `habis` setiap jam.

## Simpan massal lewat API

Buat token untuk admin (misalnya dari perintah kecil atau tes), lalu:

```bash
curl -X POST http://localhost:8080/api/v1/products/bulk \
  -H "Authorization: Bearer TOKEN" -H "Content-Type: application/json" \
  -d '[{"sku":"KAT-001","name":"Kopi Susu Besar","price":30000,"stock":9,"category_id":1},
       {"sku":"BARU-1","name":"Kopi Joss","price":12000,"category_id":1}]'
```

Jawabannya `{"received":2,"saved":2,"failed":[]}`. SKU yang sudah ada diperbarui, yang baru ditambahkan, dan baris yang salah dilaporkan dengan nomor barisnya tanpa membatalkan yang lain. Klien dengan header Bearer dan tanpa cookie sesi tidak butuh token CSRF.

## Deploy

Ikuti [docs/deploy.md](../../docs/deploy.md). Isi `APP_ENV=production`, `APP_KEY`, `APP_URL`, `DB_*`, `PANEL_ADMIN_IDS`, lalu jalankan `migrate`, `db:seed` sekali, server, dan `schedule:work`.
