# Scope token API

Token API (`auth.Bearer`) bisa diberi izin terbatas, masa berlaku, dan diikat ke satu tenant. Hanya hash SHA-256 token yang disimpan; token asli ditampilkan sekali saat dibuat.

## Membuat token

```go
plain, err := auth.IssueTokenWith(ctx, app.DB, user.ID, auth.TokenOptions{
    Name:   "kasir toko A",
    TTL:    90 * 24 * time.Hour,             // 0 = tidak kedaluwarsa
    Scopes: []string{"products:read", "transactions:write"},
    Tenant: "toko-a",                         // opsional
})
```

Nama scope: huruf kecil, angka, `_ . -`, dengan bagian aksi opsional (`products:read`). `products:*` mencakup semua scope `products`, dan `*` mencakup semuanya; berikan dua bentuk itu hanya dengan sengaja. Nama yang salah ditolak dengan `auth.ErrBadScope`.

**Token tanpa scope tidak mendapat izin apa pun** di rute yang memakai `RequireScopes`. Ini berlaku juga untuk token lama dari `auth.IssueToken`.

## Menjaga rute

```go
api.Use(tenant.Middleware(...), auth.Bearer(app.DB), auth.Required(""))
api.Group("/products", func(g *router.Router) {
    g.Use(auth.ResourceScopes("products")) // GET/HEAD/OPTIONS butuh products:read, lainnya products:write
    g.Get("/", list)
    g.Post("/", create)
})
api.Group("/users", func(g *router.Router) {
    g.Use(auth.RequireScopes("users:manage"))
    g.Get("/", users)
})
```

Di handler: `auth.TokenCan(c, "settings:manage")`.

- Pengunjung tanpa login: 401.
- Token tanpa scope yang diminta: 403 dengan `WWW-Authenticate: Bearer error="insufficient_scope", scope="..."`.
- Login lewat sesi browser tidak dibatasi scope (pengguna bertindak langsung); pakai gate (`auth.Authorize`) untuk izin per peran.
- Token yang diikat ke tenant ditolak (403) di request tenant lain dan di request tanpa tenant. Kalau `tenant.Middleware` dipasang sebelum `auth.Bearer`, penolakan terjadi di `Bearer`. Kalau sesudahnya (karena cek keanggotaan tenant butuh pengguna yang login, seperti di `examples/saas`), penolakan terjadi di `RequireScopes`, `ResourceScopes` dan `TokenCan`; jadi rute untuk token yang diikat tenant harus memakai salah satunya.

## Mengelola token

| Fungsi | Guna |
|---|---|
| `auth.Tokens(ctx, db, userID)` | daftar token pengguna (hash tidak pernah masuk JSON) |
| `auth.RevokeTokenID(ctx, db, userID, id)` | cabut satu token milik pengguna itu |
| `auth.RevokeToken(ctx, db, plain)` | cabut dengan token asli |
| `auth.RevokeTokens(ctx, db, userID)` | cabut semua token pengguna (saat ganti password) |
| `auth.ViaToken(c)` | id token request ini |
| `auth.RateKey` | kunci rate limit per token, per pengguna, lalu per IP |

## Keamanan

- Token dicari lewat hash SHA-256 dan dibandingkan lagi dengan `subtle.ConstantTimeCompare`.
- Token tidak pernah ditulis ke log (log hanya mencatat path) atau ke jawaban error.
- `last_used_at` ditulis paling sering sekali per menit.

## Migrasi untuk app lama

Kolom baru: `scopes` (teks) dan `tenant` (64). App baru dari `arves make:auth` sudah punya. App lama:

```go
migrate.Register("2026_12_20_000001_add_scopes_to_api_tokens", auth.AddTokenScopes, auth.DropTokenScopes)
```

lalu `arves migrate`. Tanpa migrasi ini, `IssueToken` dan `Bearer` tetap jalan seperti sebelumnya; hanya `IssueTokenWith` yang butuh kolom baru.
