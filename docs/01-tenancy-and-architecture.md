# 01 — Tenancy & Architecture

## 1. The hierarchy

```
Platform (you)
└── Tenant            (a hospital organization — the paying customer)
    ├── Branch        (a physical location / unit of that hospital)
    │   └── Department (Cardiology, Radiology, OPD, Pharmacy, …)
    └── ModuleConfig   (which modules this tenant/branch has enabled)
```

- **Tenant** = the customer account. Owns the subscription, global settings,
  and the master user list.
- **Branch** = a site. Most clinical and operational data (patients seen,
  stock, beds, invoices) belongs to a *branch*, not just the tenant.
- A **small clinic** = one tenant with one branch. A **hospital chain** = one
  tenant with many branches. The data model treats both the same way.

## 2. Isolation model (the key decision)

Three standard approaches:

| Model | Isolation | Cost / tenant | Operational pain |
|-------|-----------|---------------|------------------|
| Shared DB, shared schema (`tenant_id` column) | Weakest | Lowest | Lowest |
| Shared DB, schema-per-tenant | Medium | Medium | Medium (migrations × N schemas) |
| Database-per-tenant | Strongest | Highest | Highest (backups/migrations × N DBs) |

### Recommendation: **Hybrid**

- **Default tier:** shared database, shared schema. Every row carries
  `tenant_id` and (where applicable) `branch_id`.
- **Enterprise tier:** promote a large/compliance-heavy tenant to its **own
  database**. Same application code, different connection routing.

This keeps small clinics cheap to serve while letting you *sell isolation* as a
premium feature to big hospitals.

### Enforcement: defense in depth

1. **Postgres Row-Level Security (RLS)** — a policy on every tenant-scoped
   table so the database itself refuses cross-tenant reads/writes. An app bug
   cannot leak data across tenants.
2. **App-layer tenant context** — `tenant_id`/`branch_id` resolved once per
   request (from the request **subdomain** + authenticated user + selected
   branch) and injected into every query. Never trust a tenant_id coming from
   the client body. (Subdomain → tenant routing is detailed in
   [Doc 05 §1](./05-saas-admin-and-tenant-administration.md#1-subdomain-based-multi-tenancy-how-sunhmscom-works).)
3. **Connection routing** — a resolver maps the request's tenant to the right
   database (shared pool vs. dedicated DB) before any query runs.

> Rule: **no table that holds tenant data may be queried without a tenant
> filter.** Make this impossible to forget — enforce it in the data-access
> layer, not by developer discipline.

## 3. Module configuration (the "which features" model)

Modules are toggleable per tenant and (optionally) per branch.

- `Plan` defines which modules are *available* at a subscription level.
- `ModuleConfig` records which available modules a tenant/branch has *turned
  on*, plus per-module settings (e.g. pharmacy uses batch/expiry tracking:
  yes/no).
- The UI and API gate features on `ModuleConfig` — a disabled module's routes
  return 403 and its nav items don't render.

This is what makes the product "configurable": a single-doctor clinic enables
{Appointments, EMR, Billing}; a 500-bed hospital enables everything including
IPD, OT, blood bank, and insurance claims.

## 4. Onboarding engine

When a hospital signs up:

1. Create `Tenant` + first `Branch` + owner `User`.
2. Apply the chosen `Plan` → seed `ModuleConfig` with that plan's modules.
3. Seed reference data (roles, departments, common lab tests, tax rules).
4. (Enterprise) provision a dedicated database and run migrations.

Keep onboarding **declarative** — a plan/template describes the desired end
state, and the engine makes it so. That way new plans don't need new code.

## 5. RBAC (access control)

- `Role` and `Permission` are scoped by **tenant**, and a user's role
  assignment is scoped by **branch** (a nurse may work at Branch A only).
- Ship a set of **system roles** (Platform Admin, Tenant Admin, Doctor, Nurse,
  Receptionist, Pharmacist, Lab Tech, Accountant) that tenants can clone and
  customize.
- Permissions are **action + resource** (e.g. `prescription:write`,
  `invoice:refund`). The UI and API both check them.

## 6. Security & compliance (non-negotiable for healthcare)

- **Audit log**: every read/write of patient data recorded (who, what, when,
  which tenant/branch). Append-only.
- **Encryption**: TLS in transit; at-rest encryption for the DB and
  file/object storage. Consider field-level encryption for the most sensitive
  identifiers.
- **PII/PHI handling**: data-retention and deletion policies per tenant;
  right-to-erasure support if GDPR/DPDP applies.
- **Backups**: automated, encrypted, per-tier (shared pool vs. dedicated DB),
  with tested restores.
- **Compliance target** drives specifics — confirm HIPAA (US) / GDPR (EU) /
  DPDP (India) early, because it affects data residency and audit depth.

## 7. Architecture shape (proposal)

Start as a **modular monolith**, not microservices:

- One deployable app, cleanly split into modules (patients, appointments,
  billing, pharmacy, …) with explicit internal boundaries.
- Far simpler to build, test, and operate at launch; you can extract a module
  into its own service later *if* load demands it.
- Async work (notifications, report generation, claim submission) goes on a
  background job queue.

See [Doc 04](./04-tech-stack.md) for concrete technology.
