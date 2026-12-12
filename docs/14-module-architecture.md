# 14 — Module architecture and build order

**Question (2026-12-10):** build the system as modules, so that when one module breaks, only that
module and the modules that depend on it stop. Good or bad architecture?

**Answer:** good, as a **modular monolith**: one Go program, one database, strict walls between
modules. The same idea as **separate microservices** would be bad here (20 hospitals, one 8 GB VPS,
small team). Modules alone don't isolate failures; the rules in §2 do.

## 1. What breaks when something breaks

| Failure | What stops | What keeps working |
|---|---|---|
| A bug crashes one request | That request only | Everything else |
| A module misbehaves (e.g. Lab) | Lab, once its kill switch is off | All other modules |
| A module others **must** have is off (Patients) | Patients + its hard dependents (§3) | HR, beds list, settings, the console |
| A module others **can do without** is off (Billing) | Billing screens | Booking and consultations; their charges wait in the outbox and post later |
| SMS / email provider down | Messages wait and retry | Everything else |
| Worker down | Reminders, reports, reset/invite messages | All screens |
| A module fails to compile or migrate | The **new release** | The release already running |
| **Core down: PostgreSQL, Redis, sign-in, tenant resolver, the server** | **Everything** | Nothing |

The last row can't be designed away. So core stays small, changes rarely, is tested hardest, and has
backups plus System Check (Doc 13).

## 2. Rules every module follows

1. **Own folder:** `backend/internal/<module>` and `frontend/src/modules/<module>`.
2. **Own tables and migrations.** Another module never queries them; it calls the module's Go interface. Foreign keys may point only at core tables (tenant, branch, department, staff, patient).
3. **Hard vs soft dependency, declared in code.** Hard = can't work without it, direct call. Soft = send an event through the **outbox** (an event row saved in the same transaction, delivered by the worker with retries).
4. **No circular dependencies.** A test fails the build if one appears.
5. **Kill switch:** Owner/Developer can turn a module off for everyone or for one hospital, with a reason, audited. Separate from the plan switch (step 05). Hard dependents pause too and show "temporarily unavailable". Data is never touched.
6. **Crash containment:** requests recover from panics, and background goroutines start only through a `safe.Go` wrapper (an unrecovered goroutine panic kills the whole program).
7. **Resource limits:** query timeout (5 s), a cap on concurrent requests per module, and separate job queues, so one slow report can't use up the shared database connections.
8. **Frontend:** each module loads separately inside an error boundary. A broken page shows an error card; the menu keeps working.
9. **Own health check** in System Check.
10. **Additive migrations:** add first, remove a release later, so rollback is always safe.

### 2.1 Form, CRUD and input standard

A step with a form or an API that writes is not built until these pass in `make check`.

**Input rules.** The API enforces all of them; the form repeats them only to help the user.
1. Every request body has its own Go type and `Validate()`, read only through `httpx.Decode`:
   JSON only, size limit, unknown fields refused, trailing data refused.
2. Every field has: required or optional, type, maximum length, allowed format or values.
   Text is trimmed, and control characters are refused. Passwords are never trimmed.
3. Email, phone, date, money (paise, never a float) and ID use the shared checks in `internal/validate`.
4. IDs and fields the user may not set (`tenant_id`, role, status, price) come from the session or
   the database, never from the body. A referenced ID must belong to the same hospital.
5. Bad input → `422` with one message per field, so the form shows it under that field. Never a
   `500`, and never the value echoed back for passwords and codes.
6. The database repeats the important rules: `NOT NULL`, `UNIQUE`, `CHECK`, foreign keys.

**Tests per form or resource.**

| Test | Must prove |
|---|---|
| Submit | Correct data saves and is read back the same |
| Bad input | Empty, missing, too long, wrong type or format, duplicate, unknown field, huge body, control characters: clear error, nothing saved |
| Double submit | The same submit twice saves once |
| CRUD | Create, view, list, edit, delete (or deactivate) all work. Issued bills and signed records refuse edits |
| Role | Every role against the route: allowed ones succeed, all others get `403` |
| Isolation | Another hospital or branch gets `404` and changes nothing |
| Audit | Each sensitive change leaves an audit row |
| Form (Vitest) | Errors appear under the right field, the button is disabled while saving, typed data survives an error |

**Cost:** more care with interfaces and events. Worth it: the walls also let a module become its own
service later without a rewrite.

## 3. Dependency map (hospital side)

| Module | Hard (stops if this stops) | Soft (keeps working) |
|---|---|---|
| Settings, departments | core | — |
| Staff and roles | core, departments | channels (invite message waits) |
| Doctors | staff, departments | — |
| Wards and beds (records) | departments | — |
| Patients | core | channels |
| Appointments / OPD | patients, doctors | billing, channels |
| Consultations, prescriptions | patients, doctors | appointments (walk-ins still seen), inventory (free-text medicines), pharmacy, billing |
| Billing | patients, settings (tariffs) | channels, gateways |
| Lab / radiology | patients | prescriptions, billing, inventory |
| **Inventory** (items, stock, purchase) | settings (branches, departments, tax) | billing |
| Pharmacy | inventory | patients (walk-in sales continue), prescriptions, billing |
| Admissions (IPD) | patients, doctors, beds | billing |
| HR and payroll | staff | — |

Note: staff **records** and **permission checks** are different. Permission checks are core, so a
broken Staff page doesn't lock anyone out.

## 4. Build order: platform first, then hospital

Step numbers stay the same; only the order changes. Design always follows `demo/`.

### Phase A — Platform, complete

| Order | Step | Delivers |
|---|---|---|
| A1 | 00, 01 | Tools and local stack |
| A2 | 02 | Platform sign-in, audit, UI kit copied from the demo design |
| A3 | 03 | Hospitals, subdomains, isolation |
| A4 | 05 | Plans, modules, plan switch + **kill switch** |
| A5 | **04a** | Hospital sign-in as in `index.html` / `verify.html`, **Tenant Admin only**; users, roles and permission tables |
| A6 | 06 | Wizard, provisioning, **theme** (logo, colours, login background), Tenant details |
| A7 | 07 | Communication channels |
| A8 | 08 | Subscriptions, invoices, payments |
| A9 | 09 | Password reset, persona access |
| A10 | **10a** (new) | **Usage**: storage used/left, feature use, users (§5) |
| A11 | 10 | Dashboard, team, audit |
| A12 | 11 | System Check |
| A13 | **26a** | Deployments page, simple: version live, history, who and when, migration. Canary, promote/rollback buttons and System Map stay in 26 |

**Done when** `demo/creation-flow.html` runs from Owner sign-in through hospital provisioning, Tenant
Admin sign-in, payment verification and reset/support. Its staff and daily-record stages run at the
end of phases B and C.

**Why 04a is here:** the wizard creates a Tenant Admin, the Tenant Admin uploads payment proof, and
reset/persona act on hospital accounts. Without hospital sign-in, A6, A8 and A9 can't be finished or
tested.

### Phase B — Hospital records

| Order | Step | Delivers |
|---|---|---|
| B1 | 12 | Profile, branches, **departments**, tariffs |
| B2 | **04b** | **Staff / employees**, **roles** and permission picker; staff sign-in |
| B3 | 14 | **Doctors** and schedules |
| B4 | **21a** | **Wards and beds**: records, tariff, available/blocked (no admissions yet) |
| B5 | 13 | **Patients** |

### Phase C — Hospital daily work
15 appointments → **15a item list** → 16 consultations → 17 billing (bill builder) → **18 launch** →
19 lab → **20a stock and purchase** → 20 pharmacy → 21 admissions and emergency →
**21b department use** → 22 HR → 23 portal → 24 → 25 → 26.

Inventory (15a, 20a, 21b): [step 20a](./implementation/20a-inventory.md).

**Trade-off:** hospitals see daily-use features only in phase C. In return, onboarding, billing and
support work before the first hospital joins.

## 5. Usage module (10a): new, the old plan covered only plan limits

| Shown per hospital | How it is measured |
|---|---|
| Files: used / limit / left (GB) | Exact: sum of `files.size`; live on upload, nightly recount. Warn at 90%, block uploads at 100% (G12) |
| Database size | **Estimate** (rows × average row size): hospitals share tables. Not counted against the limit |
| Feature use: actions per module per day, last used | Counter per tenant + module in Redis, saved daily to `usage_daily`. Counts only |
| Users by role, active in 30 days, logins vs limit; branches vs limit | Count queries |

**Built (10a):** `internal/usage`. `usage.Room(tx, tenant, size)` must run in the transaction that records a
hospital's upload (advisory lock, 402 `storage_full` / `no_plan`). `modules.Gate` counts one action per call that gets in
(Redis hash `usage:<day>:<tenant>`, 3 days), saved at 00:15 IST to `usage_daily`; the same run writes `usage_snapshots`
(files bytes, database estimate from `tenant_db_estimate()`). Console `GET /tenants/{id}/usage`, any console role.

Whole server: disk used / left with a "full in about N days" estimate, on System Check. Tenant
details gets a **Usage** tab (the demo has only the meters on Overview). Never any patient data.
