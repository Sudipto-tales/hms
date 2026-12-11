# Backend

- One folder per module: `internal/<module>`. SQL through sqlc; no raw `pool.Query` outside `internal/db`.
- Routes: `/api/v1/platform/*` (console) and `/api/v1/app/*` (hospital).
- Migrations: numbered, with a down file, additive only.
- Wrap errors with context; never return internal errors to the client.
- Background goroutines only through `safe.Go`.
- Tests: table tests for logic; a real Postgres for RLS, money and stock.
- Never run `air version`: it starts the live reloader and hangs.
