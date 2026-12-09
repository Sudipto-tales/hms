# 04 — Tech Stack (Decided)

> Decisions locked with the product owner. Rationale kept inline so we remember
> *why* when revisiting.

## Guiding constraints

- **Healthcare data** → strong isolation, auditability, mature ecosystem.
- **Multi-tenant SaaS** → needs Row-Level Security and connection routing.
- **Small clinic → large hospital** → start simple (modular monolith), scale
  without a rewrite.
- **Portable** → must move off the current small VPS (Hostinger, 8GB RAM) to a
  bigger box / cloud later with no rewrite.

## The stack

| Layer | Choice | Why |
|-------|--------|-----|
| **Backend** | **Go** | Fast, tiny memory footprint (great on a small VPS), single static binary, excellent concurrency for an API + workers. |
| **Frontend** | **React SPA (Vite + TypeScript)** | Largest ecosystem for data-dense clinical UIs (tables, forms). SPA — **no SSR/Nuxt/Next needed** (app is behind a login; no SEO). |
| **Database** | **PostgreSQL** | **Row-Level Security** (the backbone of tenant isolation) + `JSONB` for per-module settings. MySQL lacks native RLS → wrong tool here. |
| **Cache** | **Redis** | Sessions, rate limits, hot reference data. |
| **Queue / jobs** | **Asynq** (Redis-backed) now → **NATS JetStream** at scale | Asynq = zero new infra (Redis already present). NATS added only when we split into event-driven services. |
| **API style** | REST (OpenAPI) first; GraphQL later if integrators need it | Predictable, documentable, cacheable. |
| **Auth** | Server-side sessions in Redis (opaque cookie, not JWT — Doc 10 §3.4), MFA, per-request tenant+branch context | Standard; integrates with hospital SSO later. |
| **Object storage** | S3-compatible, encrypted at rest | Scans, reports, discharge summaries, lab images. |
| **Packaging** | **Docker + Docker Compose** | Portability — the VPS becomes "just a host"; moving = move config + volumes. |

## Why PostgreSQL over MySQL (the deciding factor)

Tenant isolation (Doc 01) relies on the **database itself** refusing
cross-tenant access even when the app has a bug. Postgres provides this via
**Row-Level Security policies**; MySQL has no native equivalent. Add `JSONB`
(needed for `ModuleConfig.settings`) and stronger analytics for reports, and
Postgres is the clear choice for this product.

## Why a React SPA and NOT Nuxt/Next

- **Nuxt is a meta-framework for Vue** (and **Next.js** is React's equivalent).
  Comparing "React vs Nuxt" compares a UI library to a Vue SSR framework.
- The HMS is an **authenticated app** — no SEO, no public pages — so **SSR buys
  us little**. Its cost is real: a **second backend runtime (Node) just to
  render**, more RAM, a second deploy. On a small VPS that's wasteful.
- With Go serving the API, the lightest setup is a **static React SPA** (Vite
  build) served by nginx/CDN, calling the Go API.
- **Reconsider SSR only** if we later add a public marketing site or a
  patient-facing portal that needs SEO — and even then as a *separate* app.

> If the team strongly prefers Vue, a **Vue SPA (Vite)** is equally valid —
> still no Nuxt. The SPA-vs-SSR call stands regardless of Vue/React.

## Queue: staged plan

1. **Now — Asynq (Redis):** background jobs (appointment reminders, report
   generation, claim submission, tenant provisioning). No extra service on the
   8GB box.
   - Alternative if we'd rather not use Redis for jobs: **River** (Postgres-
     backed) — jobs become transactional with the data write.
2. **At scale — NATS JetStream:** adopt when we move to multiple services
   needing pub/sub + event streaming. Single lightweight Go binary; scales well.
   Work built behind a job interface migrates cleanly.
3. **Avoid** Kafka/RabbitMQ unless a concrete need appears — too heavy for now.

## Portability plan (changing VPS later)

Everything in **Docker Compose** from day one:

- **Stateless app containers** (Go API, Go worker) → scale by running more copies.
- **State only in Postgres + Redis volumes** → or lift to managed services later
  with no code change.
- **All config via environment variables** → nothing host-specific in code.
- Moving to a bigger VPS / cloud = move compose file + data volumes (or point at
  a managed DB). No rewrite.

### Rough RAM budget on 8GB (early stage)

| Service | ~RAM |
|---------|------|
| PostgreSQL | 1–2 GB |
| Redis | ~0.5 GB |
| Go API | 0.2–0.5 GB |
| Go worker (Asynq) | ~0.2 GB |
| React (static, nginx) | ~0.05 GB |
| **Headroom** | comfortable |

Go's small footprint is a real advantage here versus a JVM/Node backend.

## Architecture: modular monolith

- One Go deployable, internally split by module (patients, billing, pharmacy, …),
  plus a worker process for async jobs.
- Clear module boundaries so a module *could* become its own service later.
- **Not microservices at launch** — the ops cost isn't worth it until load or
  team size forces it (that's also when NATS earns its place).

## Tenant isolation mechanics

1. **Tenant resolver middleware** → reads authenticated user + selected branch,
   sets request-scoped `tenant_id` / `branch_id`.
2. **Connection routing** → shared pool for standard tenants; dedicated DB for
   enterprise-tier tenants (`Tenant.isolation_tier`).
3. **Postgres RLS policies** on every tenant-scoped table — last line of defense.
4. **Data-access layer** that cannot issue a tenant-scoped query without the
   tenant filter.

## Still open

- [x] Go web framework/router → **stdlib `net/http` + Chi** (decided 2026-12-08).
- [ ] Hosting/cloud target for scale-up and required **data residency** (compliance).
- [x] Vue vs React → **React** (decided 2026-12-08).
