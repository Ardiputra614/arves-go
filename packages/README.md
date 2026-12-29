# Paket resmi ARVES GO

Paket di folder ini tidak masuk inti framework. Setiap folder adalah modul Go sendiri, jadi app yang tidak memasangnya tidak ikut membawa kodenya.

| Paket | Pasang | Kegunaan |
|---|---|---|
| [telegram](telegram) | `arves install telegram` | `notify.Via("telegram")`, butuh `TELEGRAM_BOT_TOKEN` |
| [whatsapp](whatsapp) | `arves install whatsapp` | `notify.Via("whatsapp")`, butuh `WHATSAPP_TOKEN` dan `WHATSAPP_PHONE_ID` |
| [wagateway](wagateway) | `arves install wagateway` | `notify.Via("wagateway")` lewat wa-gateway sendiri, butuh `WA_GATEWAY_URL` dan `WA_GATEWAY_KEY` |

`arves install` menambah paket ke `app/providers/providers.go` dan variabelnya ke `.env.example`. `arves remove telegram` melepasnya lagi.
