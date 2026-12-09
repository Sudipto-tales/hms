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
- [ ] Every check in Doc 13 §1 exists and has a forced-failure test.
- [ ] A full run finishes in < 15 s.
- [ ] Support and Viewer see the summary only; Finance sees nothing.
- [ ] No check result contains patient data.

## Notes / decisions
