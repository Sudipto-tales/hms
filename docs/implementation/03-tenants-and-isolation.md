# 03 — Hospitals, branches, subdomains and data isolation (module F2)

## Purpose
This step makes the product **multi-tenant**. After it:
- every hospital has its own subdomain,
- the API knows which hospital each request belongs to,
- the database itself refuses to show one hospital's rows to another.

All hospital-side modules stand on this, so its tests are the most important in the project.

Design: [Doc 01 §2](../01-tenancy-and-architecture.md), [Doc 10 §2.2–2.3](../10-system-architecture.md).

**Depends on:** 02.
**Gaps to decide first:** G2 (Origin header), G4 (tenant state machine), G18 (slug rules).

## What we build

### Migrations
| File | Content |
|---|---|
| `000004_tenants` | `categories` (seed: hospital; clinic and shop as inactive rows), `tenants` (slug citext unique, category, status, isolation_tier, timezone, gstin, state), `branches`, `departments`, `tenant_status_events`, `reserved_slugs` |
| `000005_rls` | DB roles `hms_app` (no BYPASSRLS) and `hms_admin` (migrations, platform jobs). Helper `current_tenant_id()` reads `current_setting('app.tenant_id', true)` |

Every tenant-scoped table gets:
```sql
ALTER TABLE branches ENABLE ROW LEVEL SECURITY;
ALTER TABLE branches FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON branches
  USING (tenant_id = current_tenant_id())
  WITH CHECK (tenant_id = current_tenant_id());
```

### Go packages
| Package | Job |
|---|---|
| `internal/tenant` | Tenant, branch and department queries; `Resolver` (Origin → slug → tenant, Redis-cached for 60 s, cleared on change) |
| `internal/db` | `db.InTenant(ctx, tenantID, func(tx) error)`, which opens a transaction, runs `SET LOCAL app.tenant_id = …`, then the function. **The only way** for module code to reach tenant tables. Platform code uses `db.AsPlatform(...)` for cross-tenant reads and counts |
| `internal/httpapi` | CORS: allow `admin.<domain>` and `<existing-slug>.<domain>` with credentials; middleware `tenantFromOrigin` |

### API
- `GET /api/v1/app/tenant`: public info for the login page (name, logo, theme, status). Unknown → 404, inactive → 423.
- `GET/POST/PATCH /api/v1/platform/tenants`: minimal create/list/edit (the full wizard comes in step 06).
- `POST /api/v1/platform/tenants/{id}/status`: deactivate or reactivate with a reason code + note. Purges that tenant's sessions.

### Screens
- **Console:** a simple Hospitals list + a "quick create" form (name, slug) and an Active switch with a reason dialog.
- **Tenant app:** reads the subdomain and shows the hospital's name on a login placeholder, or a "Hospital not found" / "Access suspended" page.

## How (in order)
1. Write the tables and RLS. Write the **isolation test suite first**:
   - With tenant A set, a query on B's rows returns 0 rows.
   - An insert with B's `tenant_id` fails.
   - With no tenant set, every tenant table returns 0 rows (this is the "RLS self-test" from Doc 09).
2. Build `db.InTenant`. Add a lint rule or code review rule: no `pool.Query` outside `internal/db`.
3. Build the resolver + Redis cache + cache clearing on slug or status change.
4. CORS + Origin check + the realm rule (`/api/v1/app/*` needs a tenant origin, `/api/v1/platform/*` needs the admin origin).
5. Status change: write `tenant_status_events`, delete the `tenant:<id>:*` sessions, clear the cache.
6. Frontend: one SPA build that decides by hostname which app to show: `admin.*` → console, `<slug>.*` → hospital app.

## Client demo
1. In the console, create **Sun** and **Moon**.
2. Open `sun.localhost:5173`, which shows "Sun Hospital". `moon.localhost:5173` shows Moon. `xyz.localhost:5173` shows "Hospital not found".
3. Run the isolation tests live: they show the database refusing cross-hospital reads even when the code asks for them.
4. Deactivate Moon with the reason "Non-payment": its page switches to "Access suspended" straight away.

## Done when
- [x] The isolation test suite passes for every tenant table, and a CI check fails if a new tenant table lacks a policy.
- [x] The app connects as `hms_app`, which can't bypass RLS (checked by a test).
- [x] Reserved slugs and invalid slugs are rejected.
- [x] A status change takes effect within 1 second (sessions purged, cache cleared).

## Notes / decisions

- 2026-12-11: built. Tests: `internal/db/*_test.go` (isolation), `internal/tenant/*_test.go`, `tenants.test.tsx`, `hospital.test.tsx`.
- **New hospital table:** `tenant_id uuid NOT NULL REFERENCES tenants`, `UNIQUE (tenant_id, id)`, the three RLS lines
  from `000005_rls`, and `GRANT … TO hms_app`. A foreign key to another hospital table includes `tenant_id`, because
  foreign keys ignore RLS. A test fails if any of these is missing.
- **New console table:** add it to `global` in `isolation_test.go`. `hms_admin` gets its rights by itself.
- **Hospital data:** `deps.Data.InTenant(ctx, tenant.From(ctx).ID, func(tx) …)`. Only `internal/tenant` may use `AsPlatform`.
- **Hospital routes:** `access.Router` under `tenant.Prefix`; `tenant.Realm` has already refused unknown and switched-off
  hospitals. **04a** replaces `tenant.Guard` and must use `tenant.SessionRealm(id)` as its session realm: that is how
  switching a hospital off ends its sessions. It also replaces `Door` in `HospitalApp.tsx`, which polls every 10 s.
- After changing a tenant's row: `s.forget(ctx, slug)`, once committed.
- **API tests:** `apitest.New(t)`, then `.As("owner")` (console) or `.Hospital("sun")` (its page).
- Branch and department Go queries come in step 12, their first user; the tables exist. The wizard (06) replaces the quick-create form.
