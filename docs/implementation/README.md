# HMS — Implementation Plan (index)

**What and why** live in [`../`](../README.md) (product and design decisions).
**How and in what order** live here. Each step file says what to build, the exact
commands/files, and a **Done when** checklist. Tick a step here only when its checklist passes.

Architecture and build order: [Doc 10](../10-system-architecture.md).

**Scope (2026-12-08): hospitals only.** Clinic, medical shop and other categories stay in the
design docs and the data model (category column), but are built later. **Target: 20 hospitals.**

Stack (decided, [Doc 04](../04-tech-stack.md)): Go + Chi · React (Vite + TS) · PostgreSQL (RLS) ·
Redis · Asynq · Docker Compose · Hostinger KVM 2 VPS.

## Status

| # | Step | Status |
|---|------|--------|
| 00 | [System requirements, VPS capacity, tools to install](./00-system-requirements.md) | waiting on Docker install |
| 01 | [Repository layout, local stack, `make local-up`, ports](./01-repo-and-local-stack.md) | planned |
| 02 | Tenant core tables: tenant, branch, department, domains | todo |
| 03 | Tenant resolver (subdomain → tenant → user → branch) | todo |
| 04 | Data isolation: Postgres RLS + tenant-scoped data-access layer | todo |
| 05 | Categories, plans, modules, module config (feature gating) | todo |
| 06 | Tenant provisioning engine (create tenant + seed data from templates) | todo |
| 07 | Auth: users, sessions, MFA, single active session | todo |
| 08 | Roles and permissions (tenant roles, branch-scoped assignment) | todo |
| 09 | Subscriptions, tenant status, suspension, manual payment proofs | todo |
| 10 | Platform team access: password-reset approval, persona access | todo |
| 11 | Audit log, backups, monitoring | todo |
| 12 | Platform Console (React) on top of 02–11 | todo |
| 13 | Load test on the VPS and capacity sign-off | todo |

Later phases (tenant app modules: staff, patients, appointments, billing, pharmacy, …)
are added below once the platform core (00–13) is done.

## Mode

**Planning only (2026-12-08).** No implementation until the plan is agreed.
Already created before the pause (kept, not run in Docker): `backend/` (Go API + worker skeleton,
health check, first migration, Dockerfile) and `frontend/` (Vite React status page). Both build.

## Conventions

- One file per step: `NN-short-name.md`. Never renumber a finished step; insert as `NNa` if needed.
- Every step ends with **Done when** (checkable) and **Notes / decisions** (anything decided while building).
- Design changes go to `../` first, then the step file links to them.
