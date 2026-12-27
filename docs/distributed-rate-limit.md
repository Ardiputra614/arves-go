# Rate limit di banyak server

Instalasi dasar tidak butuh Redis. `middleware.RateLimit(limit, window, key)` menghitung di memori, per server, tanpa goroutine, dan memegang paling banyak 100.000 klien. Counter yang masih berjalan tidak pernah dibuang: saat 100.000 penuh, key baru berbagi 256 counter cadangan per jendela waktu, sehingga lebih cepat kena batas. Kalau app jalan di beberapa server di belakang load balancer, setiap server menghitung sendiri; pakai Redis untuk satu batas bersama.

## Dengan Redis

```go
r := redis.New(redis.Options{Addr: os.Getenv("REDIS_ADDR")})
store := middleware.RedisRateStore(r, "toko") // awalan kunci per app

app.Router.Group("/login", func(g *router.Router) {
    g.Use(middleware.RateLimitWith(middleware.RateOptions{
        Name:   "login",        // wajib dengan Store: memisahkan hitungan antar batas
        Limit:  10,
        Window: time.Minute,
        Store:  store,
        OnStoreError: middleware.RateFailClosed, // bawaan
    }))
    g.Post("/", login)
})
```

- **Atomik:** satu skrip Lua per request (`INCR` dan `PEXPIRE` bersama). 40 request bersamaan dari dua instance dengan batas 10 meloloskan tepat 10 (dites).
- **Jendela tetap:** dimulai pada request pertama, sama di semua server.
- **TTL otomatis:** setiap kunci kedaluwarsa bersama jendelanya, termasuk kunci yang sempat kehilangan TTL. Memori Redis terbatas pada klien dalam satu jendela.
- **Kunci aman:** kunci klien di-hash (SHA-256), jadi kunci panjang atau aneh dari request tidak menjadi kunci Redis yang panjang.
- **Retry-After** dari sisa TTL di Redis; header `X-RateLimit-Limit` dan `X-RateLimit-Remaining`.
- **Batas waktu:** setiap panggilan ke Redis paling lama `Timeout` (bawaan 250 ms) atau deadline request, mana yang lebih cepat.
- **Tanpa goroutine atau timer** tambahan per limiter.

## Batas login per akun

`auth.NewGuard(auth.GuardOptions{Store: store})` memakai penyimpanan yang sama. Kalau Redis gagal, server itu menghitung di memorinya sendiri. Penyimpanan buatan sendiri sebaiknya juga punya `Clear` (`middleware.RateClearer`), supaya password yang benar menghapus hitungan. `middleware.MemoryRateStore()` adalah versi memorinya.

## Saat Redis gagal

| `OnStoreError` | Perilaku |
|---|---|
| `RateFailClosed` (bawaan) | 503 dengan `Retry-After: 5`. Batas tidak pernah hilang diam-diam. Cocok untuk login, reset password, OTP. |
| `RateFailOpen` | Request lolos tanpa batas. Hanya untuk rute yang lebih penting tetap jalan daripada dibatasi. |
| `RateFailLocal` | Dihitung di memori server ini selama Redis gagal; batasnya jadi per server. |

Setiap kegagalan ditulis ke log dengan nama batas dan kebijakannya.

## Kunci per klien

- Bawaan: IP pengunjung (`middleware.ClientKey`), IPv6 per jaringan /64.
- IP dibaca dari `X-Forwarded-For` hanya kalau request datang dari `TRUSTED_PROXIES`; klien lain tidak bisa memalsukan IP lewat header (dites).
- `auth.RateKey`: per token API, lalu per pengguna yang login, lalu per IP. Pasang setelah `auth.Bearer` dan sesi.

```go
api.Use(auth.Bearer(app.DB), middleware.RateLimitWith(middleware.RateOptions{
    Name: "api", Limit: 600, Window: time.Minute, Store: store, Key: auth.RateKey,
}))
```

## Biaya

Diukur di mesin pengembangan (lihat [performa.md](performa.md)): memori sekitar 0,8 µs per request, lewat Redis lokal sekitar 47 µs per request (satu round trip).

## Tes

`middleware/ratelimit_test.go`: store palsu, kebijakan gagal, IP palsu, tanpa goroutine bocor; dengan `REDIS_ADDR`: berbagi batas antar dua instance, atomik, TTL, jendela habis, Redis mati.
