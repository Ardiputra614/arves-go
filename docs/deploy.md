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

Run migrations once per release: `./bin/app migrate`. Where the deploy tool
has no release command, set `DB_MIGRATE_ON_START=true` instead: the server
runs the migrations that have not run yet before it listens, and stops with
an error when one fails. Migrations must then be additive (new tables and
columns), because the old release keeps serving while the new one starts.
Start one process at a time with it on, and run a slow migration (an index
on a very large table) by hand first.

`/readyz` answers 503 while a migration has not run (check `migrations`),
so a health check on `/readyz` never sends traffic to a release whose code
expects a newer database. `/health` (also `/healthz` and `/livez`) only says
that the process answers.
Background work: run `./bin/app queue:work` and `./bin/app schedule:work`
as extra processes (systemd services or containers) when you use them.

## ARVEDEPLOY (self-hosted panel)

Set the project up as a Go app:

| Field | Value |
|---|---|
| Preset | Go (detected from `go.mod`); ARVEDEPLOY builds and starts the binary itself |
| Health check | `/readyz` (not `/health`, which passes before the database is ready) |
| Environment | the settings above, plus `DB_MIGRATE_ON_START=true` |

ARVEDEPLOY has no release command, so `DB_MIGRATE_ON_START=true` brings the
database up to date when the new release starts. It gives every release its
own port in `PORT`, and the app uses it even when `APP_PORT` is filled in
(ARVES GO versions before this one need `APP_PORT=${PORT}`). The old release
keeps serving until the new one passes `/readyz`, then it gets SIGTERM after a
short drain: let `Run` (or your own serve function) return, and let `main`
end, so the process exits.

When the health check fails, the deploy log ends with the last lines of the
app's own output. `connection refused` means the app is not on the port in
`PORT` or stopped at start, and the lines below it say why. `got 404` means
the health check path does not exist.

A database made with **Environment → Database project** works as it is. For
PostgreSQL the panel sets `DATABASE_URL`, for MariaDB `DB_CONNECTION`,
`DB_HOST` and the settings next to it, and ARVES GO reads both when `DB_DSN`
is empty. Do not copy `DB_CONNECTION` from `.env.example`: when it names
another kind of database than `DATABASE_URL`, the app stops with ARV-DB-022.
The driver must be in `main.go`, for example
`import _ "github.com/jackc/pgx/v5/stdlib"` for PostgreSQL.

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

The default HSTS covers every subdomain. If some subdomain still runs plain
HTTP, set `HSTS=host`; if the proxy sends its own header, set `HSTS=off`.

`/metrics` needs `METRICS_TOKEN` in production, and `TRUSTED_PROXIES` with a
prefix shorter than `/8` (such as `0.0.0.0/0`) stops the app (ARV-CFG-009).

The proxy must pass the visitor's address, or every visitor looks like the
proxy: one rate-limit bucket for all of them (one person could lock everyone
out of the login page) and the proxy's address in the device list.

```nginx
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
proxy_set_header X-Real-IP $remote_addr;
proxy_set_header X-Forwarded-Proto $scheme;
```

Caddy sends `X-Forwarded-For` on its own. The app believes these headers only
from addresses in `TRUSTED_PROXIES` (default `127.0.0.1/8,::1/128`, a proxy on
the same machine). When the proxy runs elsewhere, for example in another
Docker container, list its network: `TRUSTED_PROXIES=172.17.0.0/16`. Set it
empty to believe no one.
