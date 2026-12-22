# Manajemen sesi

Sesi ARVES GO disimpan di cookie terenkripsi (AES-GCM), jadi tidak butuh penyimpanan di server dan jalan di banyak instance. Kelemahannya: cookie saja tidak bisa dicabut dari server. `auth.Track` menambahkan tabel `user_sessions` (satu baris per perangkat) supaya sesi bisa dicabut sungguhan.

## Memasang

```go
auth.RegisterMigrations() // tabel user_sessions
r.Use(auth.TrackWith(app.DB, auth.TrackOptions{
    MaxSessions: 5,             // opsional: perangkat ke-6 mengeluarkan yang paling lama tidak aktif
    IdleTimeout: 7 * 24 * time.Hour, // opsional: tidak aktif selama ini = keluar, di server
}))
```

`auth.Track(db)` sama dengan tanpa batas. Pasang setelah `Sessions` (foundation memasangnya otomatis) dan sebelum handler.

## Yang terjadi

| Aksi | Dengan Track |
|---|---|
| `auth.Login(c, id)` | Sesi diganti (anti session fixation) dan perangkat langsung dicatat. |
| `auth.Logout(c)` | Baris perangkat dihapus; salinan cookie lama tidak bisa dipakai lagi. |
| `auth.RotateSession(c)` | Token CSRF baru dan kunci perangkat baru, login tetap. Panggil setelah perubahan hak (peran baru, 2FA dinyalakan, password dikonfirmasi). Salinan cookie sebelumnya tidak berlaku. |
| `auth.Devices(c, db)` | Daftar perangkat: user agent, IP, terakhir aktif, `current`. Kunci sesi tidak pernah masuk JSON. |
| `auth.LogoutDevice(c, db, id)` | Keluarkan satu perangkat milik pengguna itu. |
| `auth.LogoutOthers(c, db)` | Keluarkan semua kecuali perangkat ini. |
| `auth.LogoutEverywhere(ctx, db, userID)` | Keluarkan semua perangkat (misalnya admin mengunci akun). |
| `auth.PruneDevices(ctx, db, umur)` | Hapus baris perangkat yang lama tidak aktif; jadwalkan harian. |

Request dengan cookie yang barisnya sudah dihapus atau melewati `IdleTimeout` dikeluarkan dan diarahkan ulang ke URL yang sama (atau ke `/` kalau alamatnya bisa dibaca browser sebagai situs lain). Request yang login lewat token API tidak dicatat sebagai perangkat.

Aktivitas (`last_seen_at`) ditulis paling sering tiap 5 menit, jadi `IdleTimeout` sebaiknya jauh di atas itu. Tabel ada di database, jadi berlaku sama di semua instance.

## Pengguna yang diblokir

`auth.Active("/login", cek)` memeriksa pengguna di setiap request dan mengeluarkannya kalau `cek` menjawab false atau penggunanya sudah dihapus. Satu query kecil per request; kalau handler juga butuh datanya, simpan di context.

## Tanpa Track

`auth.Logout` dan `auth.RotateSession` tetap mengganti sesi dan token CSRF di browser itu, tapi salinan cookie yang dicuri sebelumnya tetap berlaku sampai kedaluwarsa (bawaan 2 jam, atau masa "ingat saya"). Framework sengaja tidak membuat pencabutan palsu. Pakai Track kalau butuh "keluar dari semua perangkat".

## Contoh: keluar dari semua perangkat setelah ganti password

```go
func updatePassword(c *web.Context) error {
    // ... simpan hash baru ...
    auth.RevokeTokens(c.Context(), app.DB, auth.ID(c)) // token API juga
    auth.LogoutOthers(c, app.DB)
    auth.RotateSession(c)
    return c.Redirect("/akun")
}
```

## Tes

`tests/hardening_test.go`: salinan cookie setelah logout (replay), rotasi, keluar satu dan semua perangkat, `MaxSessions`, `IdleTimeout`, dan 20 request bersamaan pada satu sesi (dengan `-race`).
