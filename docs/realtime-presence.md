# Presence realtime lintas server

Channel `presence-*` menunjukkan siapa yang sedang membuka halaman. `hub.Identify` memberi id dan info publik pengguna.

## Satu server

Tanpa Redis, daftar anggota dan event `presence:join` / `presence:leave` berlaku di server itu saja. Beberapa tab dari pengguna yang sama dihitung satu anggota: tab pertama mengumumkan join, tab terakhir yang ditutup mengumumkan leave.

## Banyak server

```go
app.Hub.PresenceTTL = time.Minute // bawaan
app.Hub.UseRedis(ctx, redis.New(redis.Options{Addr: os.Getenv("REDIS_ADDR")}), "toko")
```

`UseRedis` membuat event dan daftar anggota bersama:

- Setiap server menulis satu field per (channel, pengguna) di hash Redis `<prefix>:pr:<channel>`, berisi waktu kedaluwarsa dan info.
- **Join dan leave konsisten:** join diumumkan hanya kalau pengguna belum ada di server lain; leave hanya kalau tab terakhir di semua server tertutup. Setiap langkah adalah satu skrip Lua, jadi tidak ada kunci terdistribusi.
- **Multi perangkat:** menutup satu perangkat tidak menghapus status perangkat lain, di server mana pun.
- **Reconnect:** pengguna yang pindah server (reconnect ke instance lain) tidak memicu join atau leave palsu selama koneksinya tumpang tindih.
- **Heartbeat dan TTL:** setiap server memperbarui fieldnya tiap `PresenceTTL/3`. Server yang mati tanpa sempat leave berhenti diperbarui; server lain yang punya anggota di channel itu menghapus field kedaluwarsa dan mengumumkan leave. `Members` juga mengabaikan field kedaluwarsa.
- **Satu goroutine** heartbeat per hub, berhenti saat `ctx` selesai.
- Kalau Redis gagal, `Members` kembali ke daftar server ini dan error dicatat.

## Channel privat dan tenant

Channel `private-*` dan `presence-*` selalu butuh fungsi `allow`. Untuk SaaS, masukkan tenant di nama channel dan pakai `realtime.InTenant`, sehingga daftar anggota tidak pernah memperlihatkan pengguna tenant lain:

```go
allow := realtime.Channels{
    "presence-tenant.{tenant}.room": realtime.InTenant(func(c *web.Context, p map[string]string) bool { return auth.LoggedIn(c) }),
}.Allow
app.Router.Get("/ws", app.Hub.WebSocket(allow, realtime.WSOptions{}))
// di browser: channel = "presence-tenant.<id>.room"; di server: realtime.TenantChannel(ctx, "presence-room")
```

Sejak audit 27 Desember 2026, channel bernama `tenant.<id>.*` (juga `private-tenant.` dan `presence-tenant.`) hanya terbuka untuk request yang tenant-nya `<id>`, apa pun jawaban `allow`. Pasang `tenant.Middleware` di rute `/events` dan `/ws`. Dashboard admin tanpa tenant butuh `hub.CrossTenant`:

```go
app.Hub.CrossTenant = func(c *web.Context) bool { return auth.HasRole(c, "admin") }
```

## Batas koneksi

```go
app.Hub.MaxPerClient = 20     // per user (dari Identify) atau per IP; bawaan 100, negatif: tanpa batas
app.Hub.MaxConnections = 5000 // seluruh server ini; bawaan 10.000
```

Lewat batas, jawabannya 429. Batas ini per server, bukan gabungan semua server.

## Batasan

- Event bisa terlambat sampai `PresenceTTL` untuk server yang mati mendadak.
- Dua server yang menerima pengguna sama pada milidetik yang sama bisa sama-sama mengumumkan join; klien sebaiknya memperlakukan join sebagai "pastikan ada di daftar".

## Tes

`realtime/presence_test.go` dengan `REDIS_ADDR`: dua server, satu pengguna di dua server, tab ditutup satu per satu, server mati, dan `TestTenantChannels`.
