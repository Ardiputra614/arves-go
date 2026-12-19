# AGENTS.md

Panduan untuk agen AI dan kontributor yang mengubah repo ARVES GO.

## Aturan
- Bahasa kode sederhana: nama jelas, fungsi pendek, komentar menjelaskan maksud.
- Setiap error untuk pengguna memakai `errs.New("ARV-...")` dengan entri di `errs/catalog.go` (EN dan ID, maksimal 3 baris).
- Setiap perubahan ikut memperbarui README dan dokumen terkait.
- Jalankan `gofmt -l .`, `go vet ./...` dan `go test ./...` sebelum commit.
- Dependensi baru hanya jika benar-benar perlu. Inti saat ini: chi dan godotenv.
- Jangan menulis atribusi alat AI di commit, branch, atau PR.

## Peta paket
- `config` baca dan cek `.env`.
- `errs` format error 3 baris dan katalog kode.
- `web` Context, Handler, Kernel (penanganan error dan panic).
- `router` rute bernama di atas chi.
- `view` layout, komponen, helper template.
- `middleware` request id, log, header keamanan, batas body, CORS.
- `foundation` merakit app dan menjalankan server.
- `examples/halo` contoh terkecil.

## Progres
- Tahap 1 (inti web): selesai di branch `tahap-1-inti`.
