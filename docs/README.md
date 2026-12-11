# HMS — Hospital Management Software (Planning)

> Multi-tenant, multi-branch SaaS platform. You own one platform; hospitals
> register as **tenants**; each tenant has one or more **branches**; each
> tenant/branch configures its own **modules**.

**Status:** Planning / pre-build. These are living documents — decisions here
are proposals open to change until we lock them.

## Where things live

| You want | Go to |
|---|---|
| Rules for working on this project | [`../CLAUDE.md`](../CLAUDE.md), plus `backend/CLAUDE.md` and `frontend/CLAUDE.md` |
| **Where we are now, what's next** | [STATUS.md](./STATUS.md) |
| **Find a section without opening files** | [INDEX.md](./INDEX.md) (docs), [INDEX-demo.md](./INDEX-demo.md) (design) |
| What we build and why | Docs 01–14 below |
| How to build one step | [implementation/](./implementation/README.md) |
| How it should look | `demo/`, mapped in [Doc 12](./12-demo-design-review.md) |

Each fact lives in one place; other files link to it.

## Documents

| # | Doc | What it covers |
|---|-----|----------------|
| 01 | [Tenancy & Architecture](./01-tenancy-and-architecture.md) | Isolation model, branches, module config, RBAC, security/compliance |
| 02 | [Domain Model](./02-domain-model.md) | Every core entity, its key fields, relationships, and tenancy scope |
| 03 | [Feature Modules](./03-feature-modules.md) | The functional modules, mapped to a build phasing |
| 04 | [Tech Stack](./04-tech-stack.md) | Technology choices and the reasoning |
| 05 | [SaaS Admin & Tenant Administration](./05-saas-admin-and-tenant-administration.md) | Platform vs tenant planes, subdomains, permission delegation |
| 06 | [Auth & Access Flows](./06-auth-and-access-flows.md) | Consent-based impersonation, approval-gated password reset |
| 07 | [Communication Channels](./07-communication-channels.md) | Per-tenant channel/provider config, credentials, purpose routing |
| 08 | [Platform Console](./08-platform-console.md) | Tenant categories (Clinic / Medical Shop / Hospital), plans, module catalogue, manual payments, subscription expiry, theme |
| 09 | [Setup Flows & System Map](./09-setup-flows-and-system-map.md) | Tenant setup flows per category, module/function map, checkpoints, alerts, deployments & rollback |
| 10 | [System Architecture & Platform Login](./10-system-architecture.md) | Domains (hms.com, api., admin., hospital subdomains), realms, CORS/cookies, platform admin login, console feature list, build order |
| 11 | [Platform Gaps](./11-platform-gaps.md) | Contradictions and missing designs found in review (G1–G35), each with a proposal |
| 12 | [Demo Design Review](./12-demo-design-review.md) | Every demo screen mapped to a build step; design system; demo-vs-docs differences |
| 13 | [System Check](./13-system-check.md) | Platform health page: services, data safety, backups, providers, per-hospital checks, alerts |
| 14 | [Module Architecture & Build Order](./14-module-architecture.md) | Module rules, what stops when something breaks, dependency map, platform-first order, usage metering |

**Implementation plan (how, step by step):** [implementation/](./implementation/README.md)

## The three "models" to keep straight

1. **Tenancy model** — *how* tenants/branches are isolated. → Doc 01
2. **Domain model** — *what* data entities exist. → Doc 02
3. **Module model** — *which* features a tenant turns on. → Doc 03

## Open decisions (to resolve before build)

- [ ] Confirm hybrid tenancy (shared-schema default + DB-per-tenant premium tier)
- [x] Compliance target — **India DPDP** (platform = Data Processor; hospital = Fiduciary)
- [x] Tech stack decided — Go + React SPA + PostgreSQL + Redis + Asynq (Doc 04)
- [x] Tenant access — **subdomain-based** (`sun.hms.com`, `moon.hms.com`) via wildcard DNS (Doc 05)
- [x] Tenant categories — **Clinic, Medical Shop, Hospital**, each with its own plans and modules (Doc 08)
- [x] Payments v1 — **manual bank/UPI with proof + verification** by platform Finance; gateway later (Doc 08 §7)
- [x] Subscription expired — Tenant Admin sees **Renew**, staff see **contact your organisation** (Doc 08 §6)
- [x] Tenant theme — edited **only by the Platform Admin** (Doc 08 §5)
- [ ] Decide v1 module scope (MVP) vs. later phases — proposal in [implementation/README](./implementation/README.md) (Release column)
- [ ] Resolve platform gaps G1–G35 ([Doc 11](./11-platform-gaps.md))
