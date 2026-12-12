# 11 — System Check page (module P6)

## Purpose
Give the HMS team one page that answers "is everything working?":
- services,
- database safety (RLS, audit chain),
- backups,
- server,
- external providers,
- each hospital's setup.

It has a **Run all checks now** button and also runs on a schedule. It is the light first version
of the System Map (step 26) and fits the 8 GB VPS.

Design: [Doc 13](../13-system-check.md).

**Depends on:** 10 (console shell, roles), 07 (channel status), 08 (subscription status).
**Gaps to decide first:** G21 (monitoring scope), G5 (Developer role).

## What we build

### Migrations
`syscheck_*`: `checkpoints` (definitions synced from code), `checkpoint_results` (30 days kept, daily partitions), `alerts`, `job_runs` (every scheduled job writes start, end, status).

### Go
| Package | Job |
|---|---|
| `internal/syscheck` | Check registry: `syscheck.Register(Check{Key, Group, Interval, Warn, Fail, Severity, Runbook, Run})` |
| `internal/syscheck/checks` | Core checks from Doc 13 §1: API, worker heartbeat, Postgres, Redis, queue, scheduler, migrations, slow queries, RLS self-test + coverage, audit chain, backups, restore test, disk/CPU/RAM, TLS expiry, clock, platform email, object-storage probe, tenant channels, per-hospital checks, platform team MFA, failed-login spike |
| worker | Scheduler runs each check on its interval with a 10 s timeout; writes results; opens or closes alerts (2 failures → open; 10 min green → resolve) |
| api | `GET syscheck`, `GET syscheck/{key}/history`, `POST syscheck/run`, `GET syscheck/tenants`, `alerts` + ack/resolve |

### Screens (console › Engineering › System Check)
- Overall status banner, last run, **Run all checks now**.
- Group cards → rows (value, threshold, status, last run, Run, 24 h sparkline, runbook on failure).
- Hospitals tab (per-hospital problems).
- Alerts list (open / acknowledged / resolved).
- Dashboard "Needs attention" and the bell badge include failing checks.

## How (in order)
1. Registry + tables + scheduler + `job_runs` helper (later jobs use it too).
2. Core checks, one by one, each with a test that forces a failure (e.g. stop Redis in the test Compose).
3. Run-now endpoint + rate limit + page polling.
4. Alerts + email to Owner/Developers.
5. Per-hospital checks + Hospitals tab.
6. External uptime pinger on `/api/healthz` (covers "the checker itself is down").

## Client demo
1. Open System Check: everything green. Press **Run all checks now** and watch the rows refresh.
2. Stop the worker container: within a minute "Worker heartbeat" turns red, an alert opens and the email arrives in Mailpit. Start it again: the alert resolves after 10 min (shortened in the demo).
3. Hospitals tab: Moon shows "WhatsApp channel failing" and "Tenant Admin without second check".

## Done when
- [x] Every check in Doc 13 §1 exists and has a forced-failure test (24 checks; table tests for every status plus real breakage: Redis, Postgres, storage, mail, API, RLS leak, stale jobs). Not yet: Ledgers (each module adds its own), backup size ±30% and the real backup jobs (step 18), email bounce rate (no bounce data yet).
- [x] A full run finishes in < 15 s (`TestRunNow`).
- [x] Support and Viewer see the summary only; Finance sees nothing.
- [x] No check result contains patient data: results hold counts, table and check names only; `TestRunNow` checks no address appears.

## Notes / decisions
**11 plan (auto mode, 2026-12-12); tick as built.** G21 as proposed (no Prometheus; JSON logs, `/api/healthz`, pinger at launch). G5 done in step 10.
- [x] 11a (built 2026-12-12, green) Registry, migration 22 (`checkpoints`, `checkpoint_results` daily partitions kept 30 days, `alerts`, `job_runs`), `syscheck.Register`, runner in the worker (each check on its interval, 10 s timeout), `job_runs` helper used by the existing daily jobs (audit, notify, subscription, usage). Checks: API, worker heartbeat, Postgres, Redis, queue, scheduler, migrations, slow queries (`pg_stat_statements` if installed, else unknown), DB size, RLS self-test, RLS coverage, audit chain, disk, CPU/RAM, TLS (unknown when the address isn't https), clock (app vs database clock: no outside NTP call), platform email (SMTP dial), object storage probe, team MFA + unused Owners, failed-login spike. API: `GET /syscheck`, `GET /syscheck/{key}/history`, `POST /syscheck/run` (Owner/Developer, one full run a minute). If Redis or the worker is down, `GET /syscheck` runs the core checks in the API itself. Page: banner, Run all checks now, group cards → rows, sparkline, runbook. Support/Viewer: summary per group; Finance: nothing. The page polls only while a run is going.
- [x] 11b (built 2026-12-12, green) Alerts (2 failures → open, 10 min green → resolve, critical → email Owners and Developers), alerts list with ack/resolve, per-hospital checks + Hospitals tab, tenant channels check, backup + restore-test checks (report "not set up" until step 18 adds the backup job), dashboard Needs attention + bell badge. External uptime pinger: step 18 (needs an outside service).
- 11a as built: the worker's `syscheck:tick` runs every minute and runs the checks that are due (smallest interval 1 min, not 30 s). Run now runs in the API itself, so no polling. The audit chain check reads the nightly `audit:maintain` run (a full re-hash would overrun 10 s at 1M rows). Slow queries = running > 2 s now (`pg_stat_activity`; `pg_stat_statements` isn't installed). Clock = app vs database, no outside NTP. Catalog reads live in `internal/db/catalog.go` (sqlc can't see system views). New perm `health:view` (Owner, Support, Viewer, Developer) for the summary; `system:view` for details and Run. Redis now has `maxmemory 256mb`, `noeviction`. `DB_BUDGET_BYTES` defaults to 20 GB; `API_URL` lets the worker reach the API.
- 11b as built: an alert opens on 2 failures in a row (fail only, not warn or unknown) and closes itself after 10 min green. Critical alerts email the active Owners and Developers once per alert. Ack and resolve are audited; a second click gives 409. Per-hospital checks cover live hospitals only (setup age waits for 26a setup flows), and a hospital's problems are a warning, never an alert. "Second check" problem = an active admin with no security question. Backup checks say "not set up" until step 18 adds `backup:nightly` and `backup:restore-test` job runs. Dashboard: failing and warning checks come first in Needs attention (system:view only). The bell counts open alerts plus reset requests and opens the dashboard. The uptime pinger moves to step 18 (an outside service).

