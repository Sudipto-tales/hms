# 26 — System Map, alerts and Deployments (module P8)

## Purpose
This grows System Check (step 11) into the full engineering view from the demo:
- a live **map** of every module and its functions, with process overlays,
- function-level error and latency numbers,
- a **Deployments** page with release gates, canary rollout, "suspect release" tagging and one-click rollback.

**Demo reference:** console › Engineering › System Map (Map / Alerts / All checkpoints tabs, "Simulate incident"), Deployments.
**Design:** Doc 09 §2–3.
**Depends on:** 11 (checks, alerts), 18 (deploy pipeline).
**Gaps to decide first:** G21 (when the VPS can afford Prometheus), G34.

## What we build
- **Module registry → map:** nodes and edges generated from each Go module's declaration (step 05 registry + functions + dependencies), so the map can't drift from the code. `GET /api/v1/platform/system-map`.
- **Instrumentation:** one OpenTelemetry wrapper per module function → per-function counts, errors and p95, tagged with tenant, module and release. Prometheus (or VictoriaMetrics) for metrics; traces and Loki logs only if RAM allows.
- **Map screen:** layered SVG (Edge → Core → Modules → Data & jobs → External), status colours, impacted callers shown amber and dashed, process overlays (tenant sign-in, OPD visit, pharmacy sale, lab report, subscription payment), node panel (functions, checkpoints, depends on / used by, owner, version, runbook).
- **Deployments:** `releases` and `deployments` tables written by CI; gates (build, tests, migration dry-run, canary 10% of tenants, 10 min green, full rollout); production and staging cards; promote; roll back; alerts within 60 min of a deploy tagged *suspect: vX.Y.Z* with a Roll back button.
- **Canary:** route a tenant subset to the new API containers (Caddy upstream by tenant list).

## How (in order)
Generated static map → live status from step 11 checks → function metrics → process overlays → releases table from CI → gates → canary → suspect tagging + rollback button.

## Client demo
The "Simulate incident › Bad release" scenario from the demo, done for real on staging: deploy a
build with a broken pharmacy function. Pharmacy turns red, an alert names the suspect release, and
**Roll back** restores green.

## Done when
- [ ] The map is generated from code (no hand-edited node list).
- [ ] A rollback finishes in < 2 min without a DB restore.

## Notes / decisions
- **26a built 2026-12-12 (green):** `deployments` table (migration 23); each API and worker start records version (`APP_VERSION`), commit (`APP_COMMIT`), env, schema version, latest migration, host and `DEPLOYED_BY`. GET /deployments (Owner, Developer): live API and worker, schema applied or behind, releases newest first (live / previous / old; restarts of one version count as one release). The page warns when API and worker run different versions. From the demo `deploys` block: Production card and Releases table. Staging card, gates, promote and roll back stay in 26 (need the pipeline, step 18).

