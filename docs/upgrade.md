# Panduan upgrade

Naikkan versi framework di aplikasi:

```bash
arves upgrade            # versi terbaru
arves upgrade --to=v0.x  # versi tertentu
go test ./...
arves check
```

`arves upgrade` menjalankan `go get`, mengubah kode lama ke bentuk baru di tempat yang dikenalnya (lalu mencetak file yang diubah), menjalankan `gofmt`, `go mod tidy`, build dan `go vet`. Kalau build gagal, ia menunjuk halaman ini. Setelah itu jalankan `arves migrate` kalau ada migrasi baru dari paket yang kamu pakai, dan `arves agents:update` untuk memperbarui AGENTS.md proyek.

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
