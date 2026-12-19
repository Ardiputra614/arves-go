# Deploy ARVES GO

An ARVES GO app is one binary with its views and assets inside (go:embed),
so deploying means: build, copy, run.

## Build

```bash
arves check          # stop if it reports ERROR lines
arves build          # bin/app, about 10 MB with one database driver
```

## Settings on the server

Put these in the server's environment or in a `.env` next to the binary:

```
APP_ENV=production
APP_DEBUG=false
APP_KEY=base64:...          # arves key:generate, keep it secret and the same on every server
APP_URL=https://toko.contoh.com
APP_PORT=8080
DB_CONNECTION=postgres
DB_DSN=postgres://...
MAIL_DRIVER=smtp
```

Run migrations once per release: `./bin/app migrate`.
Background work: run `./bin/app queue:work` and `./bin/app schedule:work`
as extra processes (systemd services or containers) when you use them.

## ARVEDEPLOY (self-hosted panel)

Set the project up as a Go app:

| Field | Value |
|---|---|
| Build command | `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/app .` |
| Release command | `./bin/app migrate` |
| Start command | `./bin/app` |
| Port | the value of `APP_PORT` (8080) |
| Health check | `/healthz` |
| Environment | the settings above |

If the app uses the frontend islands, add `npm ci && npm run build` before the
Go build command.

## Docker

`arves new` writes a `Dockerfile` that builds a small distroless image running
as a non-root user:

```bash
docker build -t toko .
docker run -p 8080:8080 --env-file .env.production toko
```

## Behind a reverse proxy

Terminate TLS in Caddy or Nginx and proxy to `127.0.0.1:8080`. HSTS is sent by
the app in production. For Server-Sent Events, turn response buffering off
(the app sends `X-Accel-Buffering: no` for Nginx).
