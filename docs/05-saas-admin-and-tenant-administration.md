# 05 — SaaS Admin & Tenant Administration

> **Naming update (Doc 08 §0):** "SaaS Admin" below = **Platform Admin**;
> "Tenant Superadmin" = **Tenant Admin**. Console pages, categories and the manual
> payment flow are in [Doc 08](./08-platform-console.md).

This doc describes, in detail, everything from the **platform (SaaS) level**
down to the **tenant (hospital) level**, including the **subdomain** mechanism
and the **permission delegation** inside a hospital.

## The two control planes

```
┌─────────────────────────────────────────────────────────────┐
│  PLATFORM PLANE  — you / the SaaS company                     │
│  Accessed at:  admin.hms.com  (or app.hms.com)                │
│  Actor: SAAS ADMIN (System Admin / Platform Owner)            │
│  Job: create tenants, assign subdomains, plans, provisioning  │
└───────────────┬─────────────────────────────────────────────┘
                │ creates & points
     ┌──────────┴──────────┐
     ▼                     ▼
┌──────────────┐     ┌──────────────┐
│ TENANT PLANE │     │ TENANT PLANE │
│ Sun Hospital │     │ Moon Hospital│
│ sun.hms.com  │     │ moon.hms.com │
│ Actor:       │     │ Actor:       │
│ SUPERADMIN   │     │ SUPERADMIN   │
│ (hospital    │     │ (hospital    │
│  owner/admin)│     │  owner/admin)│
└──────────────┘     └──────────────┘
```

- **SaaS Admin** sees *all tenants*, never individual patient data.
- **Tenant Superadmin** sees *only their hospital* — all its branches, staff,
  patients, money — and **nothing of any other tenant**.
- These are two separate login worlds. A SaaS admin logging into the platform
  console is not the same account as a hospital superadmin.

---

## 1. Subdomain-based multi-tenancy (how `sun.hms.com` works)

Your root domain is `hms.com`. Each tenant gets a subdomain that routes to the
*same application* but resolves to *their* tenant context.

### The mechanics

1. **Wildcard DNS**: a record `*.hms.com → your server IP`. Any subdomain
   (`sun`, `moon`, anything) reaches your app without new DNS per tenant.
2. **Wildcard TLS certificate**: one cert for `*.hms.com` (via Let's Encrypt
   DNS challenge) so every subdomain is HTTPS automatically — no per-tenant
   cert work.
3. **Tenant resolver (in the Go API)**: on each request, read the `Origin`
   header → extract the subdomain (`sun`) → look up `Tenant WHERE slug='sun'`
   → set the request's `tenant_id`. Everything downstream (queries, RLS) is now
   scoped to Sun Hospital.
4. **Reserved subdomains**: `admin`, `app`, `www`, `api` are reserved for the
   platform — tenants can't take them.
5. **Unknown subdomain** → a clean "hospital not found" page.

### SaaS admin assigns the subdomain

When the SaaS admin creates a tenant, they set its `slug` (e.g. `sun`). That
slug **is** the subdomain. No DNS edit is needed per tenant because of the
wildcard — the tenant is instantly reachable at `sun.hms.com`.

### Custom domains (later / premium)

A hospital may want `portal.sunhospital.com` instead of `sun.hms.com`. Support
this later by letting them add a `CNAME → sun.hms.com` and issuing a cert for
that domain on demand. Store it as `Tenant.custom_domain`. Not needed for v1.

---

## 2. SaaS Admin (System Admin) — feature set

This is **your** console, at `admin.hms.com`. The SaaS admin manages the
*business of running the platform*, not the medicine.

### 2.1 Tenant management
- **Create tenant** — name, slug/subdomain, owner contact, plan.
- **Assign subdomain** — set/validate the slug; instantly live via wildcard DNS.
- **Provision** — create the first branch + the tenant's **Superadmin** account,
  seed roles/reference data, (enterprise) spin up a dedicated DB.
- **Configure communication channels** — at creation, pick provider + credentials
  per channel and route each message purpose (OTP, appointments, reports,
  marketing). See [Doc 07](./07-communication-channels.md).
- **Suspend / reactivate / delete** a tenant (e.g. non-payment) — **realtime**:
  suspension cuts all the tenant's sessions instantly. See
  [Doc 06 §4](./06-auth-and-access-flows.md#4-realtime-tenant-suspension--blocking-saas-admin-superior-access).
- **Edit tenant** — plan changes, limits, isolation tier, custom domain.

### 2.2 Plans & subscriptions
- Define **Plans** (price, billing cycle, which modules are unlocked, limits:
  max branches / users / patients).
- Assign and change a tenant's plan; handle upgrades/downgrades.
- Track subscription status, renewals, and (platform-side) invoicing of tenants.

### 2.3 Module & feature control (platform side)
- Decide which **modules** a plan exposes.
- Override module access for a specific tenant (enable a beta module for one
  hospital).

### 2.4 Onboarding engine
- A declarative template per plan that provisions a new tenant end-to-end
  (branch, superadmin, roles, departments, tax rules, starter catalogs).

### 2.5 Platform operations
- **Tenant directory & health** — list of all hospitals, status, usage, last
  activity.
- **Impersonation / support access** — enter a tenant *with consent + full
  audit* to help debug. Every such session is logged (DPDP-sensitive).
  Detailed rules in [Doc 06 §1](./06-auth-and-access-flows.md#1-saas-admin-impersonation-consent-based).
- **Password-reset approval** — approve/reject tenant-admin reset requests,
  opening the 5-min reset window. See
  [Doc 06 §2](./06-auth-and-access-flows.md#2-tenant-admin-password-reset-approval-gated-5-minute-window).
- **Global audit log** — platform-level actions.
- **Announcements / maintenance notices** to all tenants.
- **Platform metrics** — tenant count, active users, resource usage, revenue.

### 2.6 What the SaaS admin must NOT see
- Individual **patient medical records**, prescriptions, lab results of any
  tenant. Under India DPDP, hospitals are the data fiduciaries for patient
  data; the platform is a processor. Support access is the *only* exception,
  consented and audited.

---

## 3. Tenant Superadmin — feature set

This is the **hospital owner/admin**, at `sun.hms.com`. The superadmin runs
*their hospital* and, crucially, **delegates** work by creating staff accounts
and granting precise permissions. This is the heart of what you described.

### 3.1 Hospital setup
- Manage **hospital profile** (logo, address, contact, registration numbers).
- Manage **branches** (if multi-branch) and **departments**.
- Configure **enabled modules' settings** (within what the plan allows).
- Set **tax rules, service catalog & tariffs** (consultation fees, procedure
  prices, bed charges).
- Working hours, holidays, appointment slot rules.

### 3.2 Staff & user management  ← the core of your ask
- **Create staff accounts** — doctors, nurses, receptionists, pharmacists, lab
  techs, accountants, HR, branch managers.
- **Assign each staff member to a branch** (and department).
- **Assign roles** and thereby **permissions** — this is where "who can do
  what" is decided (see §4).
- Deactivate / reset / offboard staff.

### 3.3 Roles & permissions (delegation)
- Use **system roles** (prebuilt) or **create custom roles**.
- A role is a bundle of fine-grained permissions. The superadmin grants roles
  to staff. Examples the superadmin can wire up directly:
  - *"Reception Lead"* → can **add doctors**, **manage doctor appointments**.
  - *"HR Officer"* → can **handle employee attendance** & leave.
  - *"Cashier"* → can **handle payments / billing** but not edit clinical data.
  - *"Pharmacy Manager"* → can manage stock & dispensing only.
- Permissions are scoped per branch — a role granted at Branch A doesn't leak to
  Branch B.

### 3.4 Everything-in-one-system (operational oversight)
The superadmin (and whoever they delegate) runs all day-to-day hospital ops:
- **Doctors & specialists** — add/manage, specialties, schedules, consulting
  rooms.
- **Appointments** — booking, calendar, queue, reschedule/cancel, no-shows.
- **Patients** — registry oversight (clinical detail stays with clinicians).
- **Employee attendance & HR** — attendance, shifts, leave, (optional payroll).
- **Payments & billing** — invoices, collections, refunds, daily cash reports.
- **Pharmacy / inventory, lab, IPD** — per enabled modules.
- **Reports & dashboards** — revenue, footfall, doctor productivity, stock,
  outstanding dues — **for their hospital only**.
- **Notifications** — reminder templates, channels (SMS/WhatsApp/email).
- **Tenant-level audit log** — who inside the hospital did what.

### 3.5 Scope guarantee
A tenant superadmin can **never** see or touch another tenant. Enforced by the
subdomain resolver + Postgres RLS (Doc 01) + RBAC, three independent layers.

---

## 4. Permission delegation model (the "who can do what" engine)

This is what makes "one superadmin delegates everything" work cleanly.

### 4.1 Building blocks
- **Permission** = `action : resource`, e.g.
  `doctor:create`, `appointment:manage`, `attendance:record`,
  `payment:collect`, `payment:refund`, `staff:create`, `role:assign`.
- **Role** = a named bundle of permissions (tenant-scoped).
- **Assignment** = (user × role × branch) — a staff member holds a role at a
  branch.

### 4.2 Example — mapping your exact scenarios

| Superadmin wants… | Create role | Grant permissions |
|-------------------|-------------|-------------------|
| Someone who can **add doctors** | "Doctor Coordinator" | `doctor:create`, `doctor:read`, `doctor:update` |
| Someone who **manages doctor appointments** | "Appointment Manager" | `appointment:create/update/cancel`, `schedule:manage` |
| Someone who **handles employee attendance** | "HR Officer" | `attendance:record/approve`, `leave:manage`, `staff:read` |
| Someone who **handles payments** | "Cashier" | `invoice:create`, `payment:collect`, `receipt:print` |
| A **branch manager** over all of the above | "Branch Manager" | the above bundles, scoped to one branch |

The superadmin builds these from a permission picker — no code needed. New
modules add new permissions to the picker automatically.

### 4.3 Prebuilt system roles (starting point)
Tenant Superadmin, Branch Manager, Doctor, Nurse, Receptionist, Pharmacist,
Lab Technician, Accountant/Cashier, HR Officer. Tenants clone & customize them.

The starting permissions are the demo's (`demo/assets/data.js`, `PERMISSIONS` and `TENANT_ROLES`)
plus these, which the demo lacks (decided 2026-12-11):

| Added | For |
|---|---|
| `doctor:create`, `doctor:update` | Adding and editing doctors |
| `schedule:manage` | Doctor schedules and leave |
| `patient:update` | Editing patient details |
| `lab:result` | Entering lab results. The Lab Technician gets this instead of `lab:order` |
| Role **Branch Manager** | Not in the demo; everything at one branch except role and Admin changes |

### 4.4 Guardrails
- Only the **Superadmin** (and anyone they grant `role:assign` +
  `staff:create`) can create staff or hand out permissions — so delegation
  itself is a permission.
- A role can't grant a permission the **plan** doesn't include (a plan without
  the Pharmacy module has no pharmacy permissions to give).
- Sensitive actions (refunds, deleting records, exporting patient data) are
  separate permissions and audited.
- **No self-promotion** (decided 2026-12-11). Checked in the API, not only hidden in the UI:
  - nobody can grant a permission, or assign a role holding one, that they don't have themselves
    at that branch;
  - nobody can change their own roles;
  - only an Admin can edit, deactivate, reset the password of, or issue a login for an Admin;
  - the last active Admin can't be deactivated or lose the role.

---

## 5. End-to-end example — onboarding Sun Hospital

1. **SaaS admin** logs into `admin.hms.com`, clicks *Create Tenant*:
   name "Sun Hospital", slug `sun`, plan "Hospital Pro".
2. Onboarding engine provisions: tenant record, first branch "Sun Main",
   default departments, roles, tax setup, and the **Superadmin** account
   (emails the owner an invite). Subdomain `sun.hms.com` is live immediately
   (wildcard DNS + cert).
3. **Sun's Superadmin** logs into `sun.hms.com`, sets up the hospital profile,
   service prices, and appointment rules.
4. Superadmin **creates staff**: Dr. Rao (Doctor role), Priya (Receptionist +
   "Appointment Manager"), Amit (Cashier), Neha (HR Officer).
5. Each staff logs into `sun.hms.com` and sees **only** the screens their
   permissions allow. Priya can book appointments and add doctors; Amit can
   collect payments; Neha runs attendance — exactly the delegation you
   described.
6. Meanwhile **Moon Hospital** at `moon.hms.com` is a completely separate world,
   same software, zero data overlap — guaranteed by subdomain routing + RLS.

---

## 6. India DPDP notes (compliance context)

- **Hospitals are Data Fiduciaries** for their patients; **your platform is a
  Data Processor**. Contracts (DPA) must reflect this.
- **Consent & purpose** for processing patient data sits with the hospital; the
  platform provides the tooling (consent capture, audit, retention).
- **Data residency**: DPDP favors keeping personal data processable under Indian
  law — prefer India-region hosting; factor into the scale-up VPS/cloud choice.
- **Rights**: support access, correction, and erasure of patient data per
  tenant policy.
- **Audit everything** touching personal data, including SaaS-admin support
  impersonation.
