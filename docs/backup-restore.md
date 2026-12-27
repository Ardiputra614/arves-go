# Backup dan restore

`backup.Run` menulis satu file `.gz` dan `backup.Restore` memulihkannya. Jangan pernah menguji restore di database production; pakai salinan.

## Backup

```go
s.Call("backup", func(ctx context.Context) error {
    _, err := backup.Run(ctx, app.DB, backup.Options{Dir: "storage/backups", Keep: 14})
    return err
}).DailyAt("02:30").OnOneServer()
```

- SQLite: `VACUUM INTO`, tanpa alat luar. PostgreSQL: `pg_dump --format=custom`. MySQL/MariaDB: `mysqldump --single-transaction --routines --triggers`.
- Ditulis ke file sementara dengan nama unik, di-`fsync`, lalu diberi nama akhir. Proses yang mati di tengah tidak meninggalkan file yang terlihat lengkap.
- Nama file memuat waktu sampai mikrodetik dan bagian acak, jadi dua backup yang mulai bersamaan (dua server, cron tumpang tindih) tidak saling menimpa. Sebelumnya mereka bisa saling merusak; sudah diperbaiki dan dites.
- Setiap backup dicek (`backup.Verify`) sebelum backup lama dihapus (`Keep`), jadi backup rusak tidak pernah menggantikan yang bagus.
- Password tidak muncul di daftar proses (`PGPASSWORD`, `MYSQL_PWD`), termasuk DSN PostgreSQL yang menaruhnya di `?password=` atau `password='...'`.
- File backup dan file sementaranya berizin `0600`: hanya user aplikasi yang bisa membaca.
- Disk penuh saat menulis: penulisan gagal, alat dump dihentikan, file sementara dihapus.

## Restore

```go
err := backup.Restore(ctx, app.DB, "storage/backups/default_....sql.gz", "", backup.Options{})
```

File selalu dicek dulu; file terpotong atau salah jenis ditolak sebelum apa pun berubah.

| Database | Cara | Kalau gagal di tengah |
|---|---|---|
| SQLite | Ditulis di samping, dicek, file lama (termasuk `-wal`/`-shm`) disimpan sebagai `NAMA.before-restore-WAKTU`, lalu satu rename. | Database tidak berubah. Hentikan app dulu. |
| PostgreSQL | `pg_restore --single-transaction` (atau lewat `psql` dalam satu transaksi kalau klien lebih baru dari server). | Rollback; database tidak berubah. |
| MySQL / MariaDB | **Staging:** dump dimuat ke database baru `NAMA_rs_WAKTU`, lalu semua tabel ditukar dengan satu `RENAME TABLE`, yang dijalankan MySQL sebagai satu langkah atomik. Tabel lama dipindah ke `NAMA_old_WAKTU`. | Sebelum penukaran: database live tidak berubah dan database staging dihapus. Penukaran sendiri semua atau tidak sama sekali. |

### Batasan MySQL dan MariaDB

- Butuh hak `CREATE` dan `DROP` database untuk user aplikasi. Tanpa hak itu restore berhenti sebelum mengubah apa pun, dengan pesan yang menjelaskan.
- `RENAME TABLE` tidak bisa memindahkan view, trigger, procedure atau event. Database live atau backup yang punya salah satunya ditolak sebelum apa pun berubah.
- `backup.Options{Direct: true}` memuat dump langsung ke database live, pernyataan demi pernyataan, seperti versi sebelumnya. Cara ini **tidak atomik**: kegagalan di tengah bisa meninggalkan sebagian tabel sudah dipulihkan.
- Selama restore staging, data yang ditulis ke database live setelah backup dibuat akan berpindah ke `NAMA_old_WAKTU` bersama tabel lama. Hentikan penulisan (maintenance mode) saat restore.
- `NAMA_old_WAKTU` disimpan supaya bisa kembali; hapus dengan `DROP DATABASE` kalau sudah tidak perlu. Ini memakai ruang disk sebesar database lama.
- Foreign key antar tabel ikut pindah bersama tabelnya (dites di MariaDB 10.11).

## Enkripsi dan simpan di luar server

File backup berisi seluruh data pengguna dan **tidak dienkripsi** oleh `backup.Run`. Disarankan:

1. Enkripsi sebelum dikirim keluar, misalnya dengan [age](https://github.com/FiloSottile/age): `age -r <kunci publik> -o backup.sql.gz.age backup.sql.gz`. Simpan kunci privat di luar server.
2. Kirim hasilnya ke penyimpanan di luar server (bucket S3 terpisah) dengan izin tulis saja, versioning dan masa simpan, supaya server yang diretas tidak bisa menghapus backup lama.
3. Jangan taruh folder backup di dalam disk yang disajikan `Public()`.
4. Sekali sebulan, uji restore di database salinan.

Restore hanya boleh dijalankan oleh operator dengan file yang kamu percaya: jangan pernah menyambungkan `backup.Restore` ke nama file atau unggahan dari request.

## Tes

- `backup/staged_test.go`: restore staging MySQL/MariaDB (sukses, dump rusak di tengah, data sebelum restore, foreign key, view ditolak, `Direct`), backup bersamaan, restore SQLite yang terputus.
- `backup/live_test.go`: backup dan restore dengan alat asli PostgreSQL, MySQL dan MariaDB.
- `backup/verify_test.go`: file terpotong, kosong, salah jenis.

Simulasi disk penuh sungguhan belum dites otomatis; jalurnya (error tulis menghentikan dump dan menghapus file sementara) dibaca dari kode.
