# 01 — Repository layout, local stack, one-command start

Goal: one command (`make local-up`) starts the whole system on a developer machine and prints
every URL and port. The same Docker Compose shape is used on the VPS (step 11 adds production bits).

Depends on: [00](./00-system-requirements.md) (Docker, Go, pnpm installed).

## 1. Repository layout

```
hms/
├── Makefile                 # every command: make help
├── docker-compose.yml       # local stack
├── .env.example             # copy to .env; all ports/passwords live here
├── backend/                 # Go module "hms"
│   ├── cmd/api/             # HTTP API (Chi)
│   ├── cmd/worker/          # background jobs (Asynq)
│   ├── internal/
│   │   ├── config/          # env vars → Config
│   │   ├── platform/        # Postgres pool, Redis client
│   │   ├── httpapi/         # router, middleware, /api/healthz
│   │   └── <module>/        # tenant, auth, rbac, … (steps 02+)
│   ├── migrations/          # golang-migrate SQL files (000001_init = extensions)
│   ├── .air.toml            # live reload
│   └── Dockerfile           # targets: dev, api, worker
├── frontend/                # React + Vite + TypeScript (pnpm)
├── deploy/                  # production compose, Caddy, backup scripts (step 11)
├── tools/map                # prints one section of a doc or the demo
├── docs/                    # what and why
│   └── implementation/      # how and in what order (this folder)
└── demo/                    # clickable HTML prototype (reference only)
```

## 2. Local services and ports

All ports are set in `.env` so they can be changed if something on the machine already uses them.
Databases bind to `127.0.0.1` only.

| Service | Image | Port (host) | URL / use |
|---------|-------|-------------|-----------|
| web (Vite dev server) | `node:22-alpine` | **5173** | http://localhost:5173 · tenants: http://sun.localhost:5173 |
| api (Go + air live reload) | `backend/Dockerfile` target `dev` | **8080** | http://localhost:8080/api/healthz |
| worker (Asynq) | same as api | — | no port |
| postgres | `postgres:17-alpine` | **5432** | `make db` opens psql |
| redis | `redis:8-alpine` | **6379** | `make redis` opens redis-cli |
| pgweb (DB browser) | `sosedoff/pgweb` | **8081** | http://localhost:8081 |
| asynqmon (job dashboard) | `hibiken/asynqmon` | **8082** | http://localhost:8082 |
| mailpit (catches all email) | `axllent/mailpit` | **8025** UI, 1025 SMTP | http://localhost:8025 |
| files (S3 stand-in; live: Amazon S3 Mumbai) | `rustfs/rustfs:1.0.7` (MinIO images can no longer be pulled) | **9000** S3 API; tests 9100 | — |

Tenant subdomains in development use `*.localhost`: browsers send `sun.localhost` to 127.0.0.1
without any hosts-file change, so `sun.localhost:5173` and `platform.localhost:5173` work out of the box.
Vite proxies `/api` to the api container, so the browser sees one origin.

## 3. Make commands

| Command | Does |
|---------|------|
| `make help` | list all commands |
| `make local-up` | create `.env` from `.env.example` if missing → build → start all services → wait until healthy → run migrations → **print the URL/port table** |
| `make local-down` | stop everything (data kept) |
| `make local-restart` | down + up |
| `make local-ps` | status of each container |
| `make local-logs` / `make logs s=api` | follow logs (all or one service) |
| `make local-urls` | print the URL/port table again |
| `make local-reset` | **delete all local data** (asks for confirmation) |
| `make migrate-up` / `migrate-down` / `migrate-new name=x` | DB migrations (runs `migrate/migrate` image) |
| `make db` / `make redis` | psql / redis-cli inside the containers |
| `make sqlc` | generate Go from SQL (`sqlc/sqlc` image) |
| `make lint` / `make test` | golangci-lint (image) + oxlint · Go tests + frontend type-check |

## 4. Health check

`GET /api/healthz` returns `{status, checks: {postgres, redis}, host, version}`:
200 when all pass, 503 otherwise. Error details are shown only when `APP_ENV=local`.
`make local-up` waits on it, and the starter React page shows it.

## Test setup

`make check` runs everything and prints one line per part, details only on failure: Go API journey
tests against a separate test Postgres, Vitest, type-check, lint, build. No browser automation.
`make demo` serves the HTML demo at http://localhost:8090 for side-by-side comparison with React.
Optional services (pgweb, asynqmon) start only with `make local-up-all`: the dev machine has 5.6 GB RAM.

## Done when

- [x] `make check` passes, and fails when a test is broken on purpose.
- [x] `make demo` opens the demo.

- [x] `make local-up` on a clean clone starts every non-optional service and prints the table.
- [x] http://localhost:5173 shows API, postgres and redis as `ok`.
- [x] http://sun.localhost:5173 loads and shows the subdomain `sun`.
- [x] Editing a Go file reloads the API; editing a `.tsx` file hot-reloads the page.
- [x] `make local-down` then `make local-up` keeps the database data; `make local-reset` wipes it.
- [x] `make lint` and `make test` pass.

## Notes / decisions

- 2026-12-08: Redis 8 (current stable) instead of 7; Asynq supports it.
- 2026-12-08: Go 1.27, `go.mod` says `go 1.27` so the `golang:1.27-alpine` image matches.
- 2026-12-11: built. "Done when" was proven on a clean copy; browser hot-reload is the user's test.
- `make check` uses its own `postgres-test` and `redis-test` containers (ports 5433, 6380, in memory)
  and rebuilds the test database each run: up, down, up.
- All ports bind to `127.0.0.1`, not just the databases.
- chi's `RealIP` middleware was removed: it trusts spoofable headers. Step 02a (login lock by IP)
  must not use it; step 18 reads the client IP from Caddy only.
- `make sqlc` needs `backend/sqlc.yaml`, added with the first queries in 02a.
- Until step 03 adds the `hms_app` role, the API connects as the database superuser.
