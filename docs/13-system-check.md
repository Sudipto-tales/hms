# 13 — System Check (Platform Console)

A **System Check** page in the Platform Console shows in one place whether the whole platform is
healthy:
- every service,
- every external provider,
- backups,
- data isolation,
- each hospital's setup.

The team can **run all checks now** with one button, and the same checks also run on a schedule.

It is the light, first version of the System Map in [Doc 09 §2](./09-setup-flows-and-system-map.md):
- the same check definitions and tables,
- no diagram,
- no Prometheus,
- so it fits the 8 GB VPS (Doc 11 G21).

The System Map and Deployments are built on top of it later (step 26).

**Who:** Owner and Developer see everything and can run checks. Support and Viewer see a summary
(green / amber / red per group). Finance: no access. No patient data is ever shown, only IDs and counts.

## 1. What is checked

| Group | Check | Green when | How |
|---|---|---|---|
| **Core services** | API | `/api/healthz` 200 | HTTP |
| | Worker | heartbeat key in Redis < 60 s old | Redis |
| | PostgreSQL | ping < 50 ms; connections < 80% of max | SQL |
| | Redis | ping; memory < 80% of maxmemory | Redis |
| | Job queue | queue depth < 1,000; failed jobs < 20 / hour | Asynq inspector |
| | Scheduler | the daily jobs ran within the last 26 h | `job_runs` table |
| **Database** | Migrations | DB schema version = version the code expects | `schema_migrations` |
| | Slow queries | none > 2 s in the last 15 min | `pg_stat_statements` |
| | Table bloat / size | DB size < 70% of disk budget | SQL |
| **Data safety** | RLS self-test | with no tenant set, every tenant table returns 0 rows | SQL as `hms_app` |
| | RLS coverage | every table with `tenant_id` has a policy | catalog query |
| | Audit chain | hash chain unbroken for yesterday's rows | SQL |
| | Ledgers | stock and invoice balances add up; invoice numbers have no gaps | SQL (added by the modules that own them) |
| **Backups** | Last backup | < 26 h old, size within ±30% of the previous one | object-storage listing |
| | Restore test | the weekly restore passed in the last 8 days | `job_runs` |
| **Server** | Disk | < 85% | `statfs` |
| | CPU / RAM | load and memory below thresholds for 15 min | `/proc` |
| | TLS certificates | > 14 days to expiry for `*.domain` and `admin.` | TLS dial |
| | Clock | drift < 2 s | NTP check |
| **External providers** | Platform email | test SMTP connection OK; bounce rate < 5% | SMTP + `notification_log` |
| | Tenant channels | % of hospitals whose channels are `verified`; delivery success ≥ 95% in the last hour | `tenant_channel_credentials`, `notification_log` |
| | Object storage | write + read + delete a probe file | S3 API |
| **Hospitals** | Per-hospital check | each live hospital: active subscription, verified channels, Tenant Admin has MFA, no failed provisioning step, setup not stuck, usage under limits | SQL per tenant |
| **Security** | Platform team | every member has MFA; no Owner account unused for > 90 days | SQL |
| | Failed logins | no unusual spike (> 50 / 15 min) | audit log |

Each check has a **status**: ok · warn · fail · unknown (the check itself errored).

## 2. Screens

**System Check page** (Engineering › System Check):
- Top: overall status ("All systems normal" / "2 warnings" / "1 failure"), last full run time, **Run all checks now**.
- Groups as cards (Core, Database, Data safety, Backups, Server, Providers, Hospitals, Security), each with its worst status, expandable to rows: check name, value, threshold, status, last run, **Run** button, history sparkline (last 24 h).
- **Hospitals tab**: one row per hospital with its per-hospital checks, filterable by "has problems". Clicking a row opens Tenant details › Security / Setup.
- A failed check shows the **runbook** text ("what to do first") from its definition.

**Dashboard**: failures and warnings appear in *Needs attention*; a bell badge counts them.

**Alerts**: a check that fails twice in a row opens one alert (no duplicates). The alert closes when
the check is green again for 10 min. Critical alerts email the Owner and Developers (WhatsApp later).

## 3. How it is built

- **Check registry in Go** (`internal/syscheck`): each check is a function
  `func(ctx) Result{Value, Status, Detail}` with a key, group, interval, thresholds, severity and
  runbook. Modules add their own checks (e.g. pharmacy adds "stock ledger balances") the same way
  they register permissions.
- **Runner** in the worker: each check runs on its interval (30 s – 24 h) via Asynq scheduled
  tasks; a 10 s timeout per check.
- **Run now:** `POST /api/v1/platform/syscheck/run` (all or one key) enqueues the checks; the page polls for results.
- **Storage:** `checkpoints` (definitions synced from code), `checkpoint_results` (value, status, at; 30 days kept), `alerts`. These are the same tables as Doc 09 §4, so the System Map reuses them.
- **The checker must not depend on what it checks:** if Redis or the worker is down, the API runs the core checks directly when the page loads, and an external uptime pinger watches `/api/healthz` (Doc 11 G21).

### API
| Endpoint | Does |
|---|---|
| `GET /api/v1/platform/syscheck` | all checks with latest result, grouped |
| `GET /api/v1/platform/syscheck/{key}/history` | last 24 h of results |
| `POST /api/v1/platform/syscheck/run` | run all checks or one (`{key}`); Owner/Developer; rate-limited to one full run per minute |
| `GET /api/v1/platform/syscheck/tenants` | per-hospital checks |
| `GET/POST /api/v1/platform/alerts` (+ `ack`, `resolve`) | alert list and actions |

## 4. Build order

The first version is step 11 (after the console core). Each later module adds its own checks when it is built.
