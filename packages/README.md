# Paket resmi ARVES GO

Paket di folder ini tidak masuk inti framework. Setiap folder adalah modul Go sendiri, jadi app yang tidak memasangnya tidak ikut membawa kodenya.

| Paket | Pasang | Kegunaan |
|---|---|---|
| [telegram](telegram) | `arves install telegram` | `notify.Via("telegram")`, butuh `TELEGRAM_BOT_TOKEN` |
| [whatsapp](whatsapp) | `arves install whatsapp` | `notify.Via("whatsapp")`, butuh `WHATSAPP_TOKEN` dan `WHATSAPP_PHONE_ID` |
| [wagateway](wagateway) | `arves install wagateway` | `notify.Via("wagateway")` lewat wa-gateway sendiri, butuh `WA_GATEWAY_URL` dan `WA_GATEWAY_KEY` |
| [payment](payment) | `arves install payment` | pembayaran lewat Tripay, Midtrans, iPaymu atau AidiPay, dipilih dengan `PAYMENT_GATEWAY` |

## Pembayaran

```go
pay, err := payment.Default().Create(ctx, payment.Order{
    ID: "INV-1", Amount: 50000, Item: "Kaos", Method: "qris",
    Name: "Rina", Email: "rina@contoh.id",
    NotifyURL: "https://toko.id/webhook/payment", ReturnURL: "https://toko.id/pesanan/INV-1",
})
// simpan pay.ID, lalu tampilkan pay.Code (nomor VA), pay.QR, atau arahkan ke pay.URL

app.Stateless(foundation.StatelessOptions{InMaintenance: true}, func(r *router.Router) {
    r.Post("/webhook/payment", payment.Webhook(payment.Default(), orders.Paid))
})
```

- `payment.Webhook` menolak tanda tangan yang salah, menanyakan status aslinya ke gateway, dan memastikan pembayaran itu milik pesanan yang sama. Isi notifikasi tidak pernah dipercaya begitu saja.
- Di `orders.Paid`, periksa `s.State == payment.Paid` dan `s.Covers(harga)` sebelum menyerahkan barang. Notifikasi bisa datang dua kali, jadi ubah pesanan hanya kalau masih menunggu.
- Cara paling aman: bungkus dengan `payment.Fulfil(app.DB, harga, klaim, serahkan)`. Ia hanya bertindak pada status lunas yang nominalnya cocok, dan klaim serta penyerahan jalan dalam satu transaksi, jadi notifikasi ganda hanya diserahkan sekali dan penyerahan yang gagal dicoba lagi. Panggil layanan luar (kirim produk lewat API) dari job queue, bukan di dalam transaksi.
- Ganti gateway cukup lewat `PAYMENT_GATEWAY`. Pesanan lama tetap bisa dicek dengan `payment.Open("ipaymu")`.
- **Daftar metode dan biaya Tripay:** `payment.TripayFromEnv().Channels(ctx)` memberi channel yang aktif di akunmu beserta logonya, `FeeMerchant` (dipotong dari kamu) dan `FeeCustomer` (ditambahkan Tripay ke tagihan pembeli). `payment.TripayCode("bca")` memberi kode Tripay-nya.
- Key sandbox Tripay (`DEV-`) dan Midtrans (`SB-`) otomatis memakai alamat sandbox. Untuk iPaymu, atur `IPAYMU_IS_PRODUCTION`; kalau kosong mengikuti `APP_ENV=production`.

### AidiPay

`PAYMENT_GATEWAY=aidipay` dengan `AIDIPAY_API_KEY`, `AIDIPAY_PROJECT_ID` dan `AIDIPAY_WEBHOOK_SECRET`. Sandbox dipakai sampai `AIDIPAY_IS_PRODUCTION=true`.

- Metode: VA (`bca`, `bni`, `bri`, `mandiri`, `permata`, `bsi`, `muamalat`, `cimb`, `sinarmas`, `bnc`), `qris`, dan e-wallet (`dana`, `ovo`, `shopeepay`, `linkaja`, `gopay`; butuh nomor HP). Metode lain menjawab `ErrMethod`. Daftar yang aktif: `payment.AidiPayFromEnv().Channels(ctx)`.
- AidiPay menambahkan sendiri `/v1.0/transfer-va/payment`, `/v1.0/qr/qr-mpm-notify` atau `/v1.0/emoney/notify` ke Callback URL, jadi pasang `payment.Webhook` di ketiganya.
- Simpan `pay.ID` bersama pesanan: itu yang dipakai `Status`. Jawaban status VA tidak menyebut nomor pesanan, jadi cocokkan `pay.ID` dengan pesanannya sendiri.

`arves install` menambah paket ke `app/providers/providers.go` dan variabelnya ke `.env.example`. `arves remove telegram` melepasnya lagi.
