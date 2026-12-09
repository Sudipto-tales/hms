# 18 — Hardening, backups, production deploy, load test, first launch

## Purpose
This step makes it safe to put the **first real hospital** on the MVP:
- data is backed up off the server and restores have been tested,
- deploys and rollbacks are one command,
- the VPS has been proven against the target load.

Later modules (19+) ship onto this production setup.

**Design:** implementation/00, Doc 09 §3 (light version).
**Depends on:** platform core (02–11) + MVP (12–17).
**Gaps to decide first:** G16 (export / single-tenant restore), G21 (monitoring scope), G22 (staging).

## What we build
| Area | How |
|---|---|
| Production stack | `deploy/docker-compose.prod.yml`: Caddy (wildcard certificate via DNS challenge + `hms.com` landing page), api, worker, postgres, redis; only 80/443 published; log rotation, healthchecks, pinned images |
| Deploy | GitHub Actions: build → test → images → SSH deploy with migrations (expand → migrate → contract). `make deploy`, `make rollback` |
| Backups | Nightly `pg_dump`, encrypted → object storage (another bucket); keep 7 daily, 4 weekly, 12 monthly; **weekly automated restore test** (reported in System Check) |
| Monitoring | System Check (step 11) + external uptime pinger + email alerts |
| Security pass | UFW, fail2ban, SSH by key only, Docker secrets, `govulncheck`, `pnpm audit`, security headers, hourly RLS self-test |
| Staging | Second Compose project at `*.staging.<domain>` |
| Load test | k6: OPD loop + console; target p95 < 300 ms at the 20-hospital peak (implementation/00 §2) |
| Go-live kit | Data import templates (patients, doctors, tariffs CSV), onboarding checklist, support contact panel (G19), DPA/ToS text (G20) |

## How (in order)
1. Production Compose on staging → deploy pipeline → rollback drill.
2. Backups + restore test + timed real restore.
3. Security checklist.
4. Load test with seeded 20-hospital data → record results → KVM 2 or KVM 4.
5. Onboard the first hospital with the go-live kit.

## Client demo
HTTPS URLs for staging and production, last night's backup, this week's restore test passing, the
load-test report, and the first hospital live.

## Done when
- [ ] Clean VPS → running system with one documented command.
- [ ] A real restore has been done and timed.
- [ ] Load-test numbers recorded; upgrade triggers set.

## Notes / decisions
