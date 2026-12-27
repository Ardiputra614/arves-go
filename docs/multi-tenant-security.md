# Keamanan multi-tenant

Halaman ini menjelaskan apa yang dijaga framework untuk aplikasi SaaS dengan banyak tenant, apa yang tetap tanggung jawab aplikasi, dan cara memakainya. Semua yang disebut di sini ada di kode dan punya tes.

## Dari mana tenant datang

`tenant.Middleware(resolver, allow)` membaca tenant dari request (subdomain dengan `tenant.FromSubdomain("toko.app")` atau header dengan `tenant.FromHeader("X-Tenant")`) dan menaruhnya di context. Id tenant hanya boleh huruf, angka, `_` dan `-` (maksimal 64), jadi tidak bisa membawa `../` atau `:`.

Header dan subdomain dikirim oleh klien, jadi **siapa pun bisa menulis tenant mana pun**. Fungsi `allow` adalah tempat memeriksa bahwa pengguna yang login memang anggota tenant itu. `allow` nil menolak semua request (403, ARV-TNT-001). Periksa keanggotaan **dan** status tenant di sana:

```go
r.Use(tenant.Middleware(tenant.FromSubdomain("toko.app"), func(r *http.Request, id string) bool {
    return members.Has(r.Context(), auth.ID(web.NewContext(nil, nil, r)), id)
}))
```

Jangan pernah mengambil `tenant_id` dari body, query atau form. Query builder mengisinya sendiri dari context.

Halaman yang boleh dilihat siapa saja (etalase toko di subdomain) menyatakannya sendiri dengan `tenant.Public(resolver)`. Jangan pasang di depan rute yang membaca data pribadi atau mengubah data.

Token API yang diikat ke tenant hanya jalan di request tenant itu. Di rute tanpa tenant ia ditolak (403). Handler `http.Handler` biasa di luar router perlu memanggil `web.CheckGuards(r.Context())` sendiri.

## Yang dijaga query builder

Model yang menanam `database.BelongsToTenant` (id angka) atau `database.BelongsToTenantKey` (id teks):

| Operasi | Perilaku |
|---|---|
| `Get`, `First`, `Find`, `Count`, `Paginate`, `Chunk`, `CursorPaginate` | Hanya baris tenant di context. `OrWhere` dan `WhereRaw` tetap di dalam tanda kurung yang di-AND dengan kondisi tenant. |
| `Create`, `CreateMany`, `Bulk` | `tenant_id` diisi dari context; baris yang menyebut tenant lain ditolak (ARV-DB-018). |
| `UpdateMany` | Hanya baris tenant di context yang berubah; `tenant_id` tidak boleh diubah (ARV-DB-018). |
| `Save` | Ditolak kalau baris milik tenant lain; `WHERE` juga memuat `tenant_id`. |
| `Update`, `Delete`, `ForceDelete`, `Restore` | Hanya baris tenant itu; `Update` yang mengubah `tenant_id` ditolak. |
| `Upsert` | Wajib `tenant_id` di kolom unik (ARV-DB-019). |
| `With(...)` (eager loading) | Relasi milik model tenant juga dibatasi tenant, walau foreign key menunjuk ke tenant lain. |
| Soft delete bertingkat | Anak dari tenant lain tidak ikut terhapus. |
| `Transaction` | Sama; scope datang dari context, bukan dari koneksi. |
| Tanpa tenant di context | Semua operasi gagal dengan ARV-DB-017, tidak pernah mengenai semua tenant. |

`WhereRaw` menolak kondisi yang tidak utuh: kurung atau kutip yang tidak tertutup, komentar (`--`, `/*`, dan `#` di MySQL) dan `;` (ARV-DB-020). Tanpa ini, `WhereRaw("1=1)) OR ((1=1")` bisa keluar dari scope tenant.

## Akses lintas tenant dan jejak audit

Alasan wajib diisi (ARV-DB-023). Di production, batasi siapa yang boleh lewat `GuardCrossTenant`; error dari sana menolak query (ARV-DB-024):

```go
app.DB.GuardCrossTenant(func(ctx context.Context, c database.CrossTenant) error {
    if c.Tenant != "" { // request milik tenant tidak boleh keluar dari tenantnya
        return errors.New("lintas tenant di request tenant")
    }
    return nil
})
```

`WithoutTenant("alasan")` mematikan scope untuk satu query, misalnya laporan admin atau perintah pemeliharaan. Setiap query seperti itu pada model tenant dicatat:

```go
app.DB.OnCrossTenant(func(ctx context.Context, c database.CrossTenant) {
    // c.Table, c.Action (read, count, create, update, delete, restore, save), c.Reason, c.Tenant
    auditLog.Write(ctx, c)
})
```

Tanpa `OnCrossTenant`, query ini dicatat di log level Info. `model:prune` memakai `WithoutTenant("model:prune")`, jadi pruning model tenant sekarang jalan (sebelumnya gagal ARV-DB-017).

## SQL mentah

`db.Exec` dan `db.Query` **tidak** dibatasi tenant; framework tidak bisa membaca SQL tulisanmu. Tulis `tenant_id` sendiri sebagai parameter:

```go
id, _ := tenant.ID(ctx)
rows, err := db.Query(ctx, "SELECT SUM(total) FROM invoices WHERE tenant_id = ?", id)
```

Sebisa mungkin pakai query builder.

Untuk tabel dengan `tenant_id`, pakai `db.TenantQuery` dan `db.TenantExec`: setiap tanda `{tenant}` di luar kutip dan komentar diisi tenant dari context, tanpa tenant ditolak (ARV-DB-017), tanpa tanda ditolak (ARV-DB-025):

```go
rows, err := db.TenantQuery(ctx,
    "SELECT id, total FROM invoices WHERE tenant_id = {tenant} AND total > ?", 1000)
```

Helper ini memastikan nilainya benar; kondisi `tenant_id` tetap harus ditulis di setiap SELECT, JOIN dan subquery.

## Cache, file, job dan realtime

- **Cache:** `cache.ForTenant(store)` menaruh kunci di `tenant:<id>:...`. Tanpa tenant di context, Get/Set/Delete gagal dengan `cache.ErrNoTenant`, tidak jatuh ke kunci bersama.
- **File:** `storage.ForTenant(ctx, disk)` menyimpan file di `tenants/<id>/`, menolak nama dengan `..` atau NUL, dan gagal tanpa tenant (`storage.ErrNoTenant`). `Local.Public()` tidak menyajikan `tenants/` (kecuali `PublicTenants: true`); di S3, URL publik bisa dibuka siapa pun yang punya linknya. Sajikan file rahasia lewat handler yang mengecek tenant atau link bertanda tangan.
- **Queue:** job membawa tenant dari context saat `Push` dan berjalan dengan tenant yang sama. Setiap job dibungkus, jadi payload dari input pengguna (misalnya body request yang diteruskan apa adanya) tidak bisa memilih tenant job-nya. Celah ini ada di versi sebelumnya dan sudah diperbaiki.
- **Realtime:** beri nama channel dengan tenant dan pakai `realtime.InTenant(rule)`:

```go
allow := realtime.Channels{
    "tenant.{tenant}.orders":        realtime.InTenant(realtime.Public),
    "presence-tenant.{tenant}.room": realtime.InTenant(loggedIn),
}.Allow
app.Hub.Publish(realtime.TenantChannel(ctx, "orders"), "created", order)
```

Channel `tenant.<id>.*` hanya terbuka untuk request tenant `<id>`, jadi pasang `tenant.Middleware` di rute `/events` dan `/ws`. Lihat [realtime-presence.md](realtime-presence.md).

- **Token API:** token bisa diikat ke satu tenant (lihat [api-token-scopes.md](api-token-scopes.md)).
- **Panel admin dan export:** memakai query builder, jadi ikut dibatasi tenant di context; tanpa tenant mereka gagal ARV-DB-017.

## Tes yang membuktikan

`database/tenant_test.go` dan `database/tenant_hardening_test.go` (baca, tulis, hapus, restore, chunk, bulk, transaksi, `WhereRaw`, eager loading, cascade, audit, prune), `queue/audit_test.go` (`TestPayloadCannotChooseItsTenant`), `cache/tenant_test.go`, `storage/tenant_test.go`, `realtime/presence_test.go` (`TestTenantChannels`), `tests/hardening_test.go` (token per tenant). Tes database juga jalan di PostgreSQL, MySQL, MariaDB dan SQL Server di CI.

## Batasan

- SQL mentah tidak dibatasi (lihat di atas).
- Isolasi ada di aplikasi, bukan di database (bukan row-level security PostgreSQL atau database per tenant). Bug di kode yang memakai `WithoutTenant` atau SQL mentah tetap bisa membocorkan data; jejak audit membantu menemukannya.
