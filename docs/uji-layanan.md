# Menguji ke layanan asli

Tes biasa (`go test ./...`) tidak menyentuh layanan luar, jadi aman dijalankan kapan saja. Panduan ini untuk tes yang benar-benar mengirim pesan Telegram dan WhatsApp, menyimpan file di S3, dan memanggil webhook milikmu. Tes ini hanya jalan kalau variabelnya diisi; tanpa itu tes dilewati (`SKIP`).

Aturan aman:

- Isi token hanya di terminal, untuk satu perintah. Jangan simpan di file yang ikut ke Git, dan jangan kirim lewat chat.
- Pakai bot, nomor dan bucket khusus tes. Hapus atau cabut tokennya setelah selesai.
- Setiap tes yang lulus menulis `--- PASS` di akhir. Tes yang gagal menulis `--- FAIL` dan alasannya.

CI di GitHub sudah menjalankan dua di antaranya sendiri: Redis dan S3 (dengan MinIO). Yang butuh akunmu (Telegram, WhatsApp, AWS atau Cloudflare R2) hanya bisa kamu jalankan.

## Telegram

1. Di Telegram, buka chat dengan **@BotFather**, kirim `/newbot`, lalu isi nama dan username bot (harus berakhir dengan `bot`). BotFather membalas dengan token, bentuknya seperti `123456789:AAF...`.
2. Buka bot barumu dan tekan **Start**, atau kirim pesan apa saja. Bot tidak bisa mengirim pesan ke orang yang belum pernah memulai chat dengannya.
3. Cari chat id kamu: buka `https://api.telegram.org/bot<TOKEN>/getUpdates` di browser (ganti `<TOKEN>`). Cari bagian `"chat":{"id":123456789` dan salin angkanya. Kalau hasilnya kosong, kirim satu pesan lagi ke bot lalu muat ulang.
4. Jalankan dari folder framework:

```bash
cd packages/telegram
TELEGRAM_TEST_TOKEN="123456789:AAF..." TELEGRAM_TEST_CHAT="123456789" go test -run TestLive -v ./...
```

Berhasil kalau terminal menulis `--- PASS: TestLive` dan pesan "Tes ARVES GO" muncul di chat bot.

| Pesan error | Artinya |
|---|---|
| `answered 401` | token salah atau sudah dicabut |
| `chat not found` | chat id salah, atau kamu belum menekan Start di bot |
| `bot was blocked by the user` | bot diblokir; buka bot dan tekan Start lagi |

## WhatsApp (Cloud API dari Meta)

1. Buka [developers.facebook.com](https://developers.facebook.com), masuk, pilih **My Apps** lalu **Create App**. Pilih kegunaan yang menyebut WhatsApp atau tipe **Business**, lalu tambahkan produk **WhatsApp**. Tampilan Meta sering berubah, tapi isinya sama.
2. Buka **WhatsApp > API Setup**. Di halaman itu ada:
   - **Temporary access token**: berlaku 24 jam. Ini `WHATSAPP_TEST_TOKEN`.
   - **Phone number ID** dari nomor tes Meta: ini `WHATSAPP_TEST_PHONE_ID`.
   - Kolom **To**: tambahkan nomor WhatsApp kamu dan masukkan kode yang dikirim ke nomor itu. Hanya nomor di daftar ini yang boleh menerima pesan dari nomor tes.
3. Dari WhatsApp kamu, kirim pesan apa saja ke nomor tes Meta. WhatsApp hanya mengantar teks bebas dalam 24 jam setelah penerima terakhir menulis.
4. Jalankan (nomor tanpa `+`, diawali kode negara):

```bash
cd packages/whatsapp
WHATSAPP_TEST_TOKEN="EAAG..." WHATSAPP_TEST_PHONE_ID="1234567890" WHATSAPP_TEST_TO="6281234567890" go test -run TestLive -v ./...
```

Berhasil kalau terminal menulis `--- PASS: TestLive` dan pesan "Tes ARVES GO" masuk ke WhatsApp kamu.

Mau menguji template? Buat template di **WhatsApp Manager** dengan dua variabel di badan pesan (`{{1}}` untuk judul, `{{2}}` untuk isi), tunggu disetujui, lalu tambahkan `WHATSAPP_TEST_TEMPLATE="nama_template"` dan `WHATSAPP_TEST_TEMPLATE_LANG="id"` ke perintah di atas. Template tidak terikat batas 24 jam.

| Pesan error | Artinya |
|---|---|
| `answered 401` atau kode `190` | token kedaluwarsa (token sementara hanya 24 jam); buat yang baru di API Setup |
| kode `131030` | nomor penerima belum ada di daftar **To** |
| kode `131047` | lewat 24 jam sejak penerima terakhir menulis; kirim pesan ke nomor tes dulu, atau pakai template |

Untuk app sungguhan, buat **System User** di Business Settings dan beri token permanen, lalu isi `WHATSAPP_TOKEN` dan `WHATSAPP_PHONE_ID` di `.env` server.

## Gateway WhatsApp milikmu sendiri (webhook)

`notify.Webhook` ada di inti, jadi tidak butuh paket. Webhook mengirim POST berisi JSON seperti ini:

```json
{"user_id":0,"email":"","phone":"6281234567890","telegram_chat":"","title":"Tes ARVES GO",
 "body":"Kalau ini sampai, webhook bekerja.","url":"","text":"Tes ARVES GO\nKalau ini sampai, webhook bekerja.",
 "sent_at":"2026-12-19T03:00:00Z"}
```

Dengan secret, ada header `X-Arves-Timestamp` dan `X-Arves-Signature`. Gateway yang ditulis dengan ARVES GO bisa mengeceknya dengan `notify.VerifyWebhook(r, secret, 0)`. Gateway lain menghitung HMAC-SHA256 dari `timestamp + "." + body` dengan secret yang sama dan membandingkannya dengan isi header setelah `sha256=`.

```bash
NOTIFY_TEST_WEBHOOK_URL="https://wa.contoh.com/kirim" NOTIFY_TEST_WEBHOOK_SECRET="rahasia-bersama" NOTIFY_TEST_PHONE="6281234567890" \
  go test -run TestWebhookLive -v ./notify
```

Berhasil kalau `--- PASS: TestWebhookLive` dan gateway menerima permintaannya. Gateway yang menjawab selain 2xx membuat tes gagal dengan kode jawabannya.

## S3 (Amazon S3, Cloudflare R2, MinIO)

Tes menyimpan tiga file di dalam `arves-test/<waktu>/` (termasuk satu file 6 MB), membaca ulang isinya, mencoba link bertanda tangan, lalu menghapus semuanya. Tes juga memastikan secret yang salah ditolak.

**MinIO di komputer sendiri** (butuh Docker):

```bash
docker run -d --name minio -p 9000:9000 -e MINIO_ROOT_USER=arvesminio -e MINIO_ROOT_PASSWORD=arves-minio-secret minio/minio server /data
S3_TEST_ENDPOINT="http://127.0.0.1:9000" S3_TEST_BUCKET="arves-tes" S3_TEST_KEY="arvesminio" S3_TEST_SECRET="arves-minio-secret" \
  S3_TEST_PATH_STYLE=1 S3_TEST_CREATE_BUCKET=1 go test -run TestS3Live -v ./storage
```

**Amazon S3:**

1. Di konsol AWS, buka **S3** dan buat bucket, misalnya di region `ap-southeast-3` (Jakarta).
2. Di **IAM**, buat user khusus tes dengan izin hanya untuk bucket itu (`s3:PutObject`, `s3:GetObject`, `s3:DeleteObject`), lalu buat **access key** untuk user itu.
3. Jalankan:

```bash
S3_TEST_REGION="ap-southeast-3" S3_TEST_BUCKET="nama-bucket" S3_TEST_KEY="AKIA..." S3_TEST_SECRET="..." \
  go test -run TestS3Live -v ./storage
```

**Cloudflare R2:**

1. Di dasbor Cloudflare, buka **R2** dan buat bucket.
2. Pilih **Manage R2 API Tokens**, buat token dengan izin **Object Read & Write** untuk bucket itu. Cloudflare menampilkan Access Key ID, Secret Access Key dan alamat endpoint `https://<account-id>.r2.cloudflarestorage.com`.
3. Jalankan:

```bash
S3_TEST_ENDPOINT="https://<account-id>.r2.cloudflarestorage.com" S3_TEST_REGION="auto" S3_TEST_BUCKET="nama-bucket" \
  S3_TEST_KEY="..." S3_TEST_SECRET="..." go test -run TestS3Live -v ./storage
```

Berhasil kalau terminal menulis `--- PASS: TestS3Live`.

| Pesan error | Artinya |
|---|---|
| `S3 answered 403` dengan `SignatureDoesNotMatch` | secret salah, atau region tidak sama dengan region bucket |
| `S3 answered 403` dengan `AccessDenied` | key benar tapi tidak punya izin ke bucket itu |
| `S3 answered 404` dengan `NoSuchBucket` | nama bucket salah; untuk MinIO tambahkan `S3_TEST_CREATE_BUCKET=1` |
| `S3 answered 301` | region salah; isi `S3_TEST_REGION` sesuai region bucket |

## Redis

```bash
REDIS_ADDR="127.0.0.1:6379" go test -v ./redis ./cache ./realtime
```

Berhasil kalau semua paket menulis `ok`. Tes Redis memakai kunci berawalan `arves` dan menghapusnya lagi.
