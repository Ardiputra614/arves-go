# Pindah halaman tanpa muat ulang

Halaman terasa seperti aplikasi (SPA): klik link tidak memuat ulang seluruh halaman, ada garis loading di atas, dan perpindahannya halus. Server tetap mengirim HTML lengkap seperti biasa, jadi SEO, link yang dibuka langsung dan pengunjung tanpa JavaScript tidak berubah.

## Pasang

Tambahkan satu baris di `<head>` layout, sebelum script aplikasi:

```html
{{arves_navigate}}
<script src="{{asset "js/app.js"}}" defer></script>
```

Tanpa baris itu tidak ada yang berubah. File-nya dikirim framework dari `/assets/_arves/` (ikut diperbarui saat versi ARVES GO dinaikkan) dan lolos CSP bawaan.

## Yang dipindah, yang tidak

| Aksi | Perilaku |
| --- | --- |
| Klik link ke halaman di situs sendiri | Tanpa muat ulang |
| Form `GET` (misalnya pencarian) | Tanpa muat ulang |
| Form `POST`, `PUT`, `DELETE` | Seperti biasa (muat penuh), dengan garis loading. Login, checkout, CSRF dan pengalihan ke pembayaran tidak berubah |
| Link ke situs lain, `target="_blank"`, `download`, `rel="external"` | Seperti biasa |
| Berkas (`.pdf`, `.png`, `.xml`, ...) dan jawaban yang bukan HTML | Seperti biasa |
| Halaman tujuan memakai CSS/JS lain, misalnya layout admin | Muat penuh otomatis |
| Halaman dengan `<script>` di body (iklan, widget) | Muat penuh otomatis, dari dan ke halaman itu. `application/ld+json` tidak dihitung |

Matikan untuk satu link, form atau bagian halaman dengan `data-nav="off"`, atau untuk satu halaman tujuan dengan `<meta name="arves-nav" content="off">` di `<head>`.

Pakai `data-nav="off"` pada link `GET` yang mengubah sesuatu (misalnya link verifikasi sekali pakai): kalau halaman tujuannya ternyata harus dimuat penuh, alamatnya diminta dua kali.

Yang diperbarui saat pindah: isi `<body>`, `<title>`, `meta` (termasuk `csrf-token`), `canonical` dan JSON-LD. Alamat di browser ikut berubah, tombol kembali dan posisi gulir tetap bekerja. Atribut di `<html>` (misalnya kelas mode gelap) tidak disentuh.

## Script aplikasi

`DOMContentLoaded` hanya terjadi sekali. Kalau script memasang sesuatu pada elemen halaman, pasang lagi setelah pindah, dan hentikan timer atau koneksi halaman lama:

```js
function pasang() { /* cari elemen di document.body dan pasang */ }
function bersihkan() { /* clearInterval, EventSource.close() */ }

document.addEventListener("DOMContentLoaded", pasang);
document.addEventListener("arvesnav:before-swap", bersihkan);
document.addEventListener("arvesnav:load", pasang);
```

Listener pada `document` atau `window` (delegasi klik) cukup dipasang sekali. `arves.js` (realtime) dan htmx diurus sendiri. Proyek lama yang sudah punya `public/js/arves.js` perlu menyalin versi terbaru dari `examples/katalog/public/js/arves.js` sebelum memakai `{{arves_navigate}}` bersama `data-arves-channel`.

## Tampilan

Ganti warna garis loading di CSS aplikasi:

```css
:root { --arves-bar: #e11d48; }
```

Pengunjung yang meminta gerakan dikurangi (`prefers-reduced-motion`) tidak mendapat animasi.
