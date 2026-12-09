# HMS — Implementation Plan (index)

**What and why** live in [`../`](../README.md) (product and design decisions).
**How and in what order** live here. Each step file says:
- what the step is **for**,
- what gets built (tables, API, screens),
- **how**, in order,
- a **client demo** script,
- a **Done when** checklist.

Tick a step here only when its checklist passes.

- Architecture: [Doc 10](../10-system-architecture.md).
- Open gaps: [Doc 11](../11-platform-gaps.md).
- Demo screens → steps: [Doc 12](../12-demo-design-review.md).
- System Check: [Doc 13](../13-system-check.md).

**Scope (2026-12-08): hospitals only.** Clinic, medical shop and other categories stay in the
design docs and the data model (category column), but are built later. **Target: 20 hospitals.**

Stack (decided, [Doc 04](../04-tech-stack.md)): Go + Chi · React (Vite + TS) · PostgreSQL (RLS) ·
Redis · Asynq · Docker Compose · Hostinger KVM 2 VPS.

**Reference design:** the demo in `demo/`. Every screen in it is mapped to a step below (Doc 12 §3–4).

## Approach (decided 2026-12-10): module by module, after a thin foundation

We don't design every migration up front. Each module brings **its own migrations, API, screens,
tests and a demo**, so the client sees working progress after every step, and each table is
designed when its screen proves what it needs. Everything stands on the **foundation** (00–05).
After that, the platform track and the hospital track can run in parallel.

```
FOUNDATION   00 tools ─▶ 01 local stack ─▶ 02 platform login ─▶ 03 hospitals + isolation ─▶ 04 hospital login & roles ─▶ 05 plans & modules
                                                                                                     │
          ┌──────────────────────────────────────────────────────────────────────────────────────────┴───────────┐
          ▼                                                                                                       ▼
PLATFORM  06 wizard ─▶ 07 channels ─▶ 08 subscriptions & payments ─▶ 09 access requests ─▶ 10 dashboard/team/audit ─▶ 11 System Check
HOSPITAL  12 settings ─▶ 13 patients ─▶ 14 doctors ─▶ 15 appointments/OPD ─▶ 16 EMR + Rx ─▶ 17 billing & payments   (= MVP)
          └─────────────────────────────────────────┬────────────────────────────────────────────────────────────┘
                                                    ▼
LAUNCH                                  18 hardening, backups, deploy, load test, first hospital
                                                    ▼
GROWTH    19 lab & radiology · 20 pharmacy/POS/stock · 21 IPD & emergency · 22 HR & payroll · 23 patient portal
          24 role dashboards, analytics, assistant · 25 setup-flow designer · 26 system map & deployments
```

## All steps

**Release** column = **proposal only**. Mark each row **Now** or **Future** when you review.

| # | Step | For | Depends on | Demo screens | Proposed release | Your decision |
|---|------|-----|------------|--------------|------------------|---------------|
| 00 | [System requirements, tools](./00-system-requirements.md) | Machines ready | — | — | v1 | |
| 01 | [Repo, local stack, `make local-up`](./01-repo-and-local-stack.md) | One command runs everything | 00 | — | v1 | |
| 02 | [Platform login, team, audit, UI kit](./02-platform-login.md) | Secure console entry; shared building blocks | 01 | Console sign-in | v1 | |
| 03 | [Hospitals, subdomains, isolation](./03-tenants-and-isolation.md) | Multi-tenancy that the database enforces | 02 | All Tenants (basic) | v1 | |
| 04 | [Hospital login, staff, roles](./04-tenant-login-staff-roles.md) | Staff sign in with exact permissions; trusted-device admin check | 03 | `index.html`, `verify.html`, Staff & Users, Roles | v1 | |
| 05 | [Plans, modules, feature switches](./05-plans-and-modules.md) | Sellable modules + limits | 03, 04 | Plans & Modules | v1 | |
| 06 | [New-hospital wizard, provisioning, theme](./06-new-hospital-wizard.md) | Onboard a hospital in one flow | 04, 05 | Add Tenant, Tenant details | v1 | |
| 07 | [Communication channels](./07-communication-channels.md) | Hospital email/SMS/WhatsApp | 02, 03 | Communication | v1 | |
| 08 | [Subscriptions, invoices, manual payments](./08-subscriptions-and-payments.md) | HMS gets paid; access follows payment | 06, 07 | Subscriptions, Payments, Receiving Accounts, tenant Subscription | v1 | |
| 09 | [Access requests: reset, persona](./09-access-requests.md) | Safe support tools | 04, 02 | Access Requests, persona banner | v1 | |
| 10 | [Dashboard, team, audit viewers](./10-console-dashboard-team-audit.md) | Run the business day to day | 08, 09 | Dashboard, Platform Team, Audit Log | v1 | |
| 11 | [**System Check**](./11-system-check.md) | One page: is everything working? | 10, 07, 08 | (new) Engineering › System Check | v1 | |
| 12 | [Hospital settings, departments, account](./12-hospital-settings-account.md) | Hospital basics + setup checklist | 04, 05 | Settings, Departments, Account Details | v1 | |
| 13 | [Patients, profile, health card](./13-patients.md) | One patient record per hospital | 04, 12 | Patients, profile, `card.html` | v1 | |
| 14 | [Doctors and schedules](./14-doctors-schedules.md) | Slots to book against | 04, 12 | Doctors, Schedules | v1 | |
| 15 | [Appointments and OPD queue](./15-appointments-opd.md) | Front-desk flow, live queue, reminders | 13, 14 | Calendar, OPD Queue, display | v1 | |
| 16 | [Consultations and prescriptions](./16-consultations-prescriptions.md) | Doctor's workspace, signed records, paper Rx | 15 | Consultations, Prescriptions | v1 | |
| 17 | [Billing, patient payments, gateways](./17-billing-patient-payments.md) | Collect money; **MVP complete** | 13, 12 | Billing, Payments (4 tabs) | v1 | |
| 18 | [Hardening and first launch](./18-hardening-and-first-launch.md) | Safe for a real hospital | 11, 17 | — | v1 | |
| 19 | [Lab and radiology](./19-lab-radiology.md) | Orders → verified reports | 16, 17 | Laboratory, Radiology | v1.1 | |
| 20 | [Pharmacy, POS, stock](./20-pharmacy-pos-stock.md) | Dispense, sell, batch ledger | 16, 17 | Pharmacy (4 tabs), Pharmacies | v1.1 | |
| 21 | [IPD and emergency](./21-ipd-emergency.md) | Beds, admissions, triage | 13, 16, 17 | Bed Management, Emergency | v1.2 | |
| 22 | [HR, attendance, payroll](./22-hr-attendance-payroll.md) | People operations + self-service | 04 | HR & Payroll, My Work | v1.2 | |
| 23 | [Patient portal](./23-patient-portal-health-card.md) | Patients see their own records | 13–17 | Patient view | v1.2 | |
| 24 | [Role dashboards, analytics, assistant](./24-dashboards-analytics-assistant.md) | Per-role homes, reports, finishing layer | 13–22 | Role dashboards, Analytics, assistant | later | |
| 25 | [Setup-flow designer](./25-setup-flows.md) | Edit onboarding checklists without code | 12, 06, 10 | Setup Flows | later | |
| 26 | [System map and deployments](./26-system-map-deployments.md) | Full engineering view, canary, rollback | 11, 18 | System Map, Deployments | later | |

### Client demo milestones
| Milestone | After step | What the client sees |
|---|---|---|
| M1 | 03 | Separate hospitals on separate subdomains; the DB blocks cross-hospital reads |
| M2 | 05 | Demo-style sign-in; staff with exact permissions; modules switch on and off by plan |
| M3 | 07 | A hospital onboarded end to end from the console, with its own branding and messaging |
| M4 | 11 | The full HMS business side + System Check |
| M5 | 17 | **MVP loop**: book → see doctor → prescribe → pay |
| M6 | 18 | First hospital live on the VPS, with backups and a load-test report |
| M7+ | 19–26 | One new module per demo |

The platform track (06–11) and the hospital track (12–17) are independent after step 05, so with
two developers they can run at the same time; with one, alternate them so every client meeting has
something new from each side.

## Before step 02 can start
1. Docker installed (step 00).
2. Gaps decided: **G3** (path prefix), **G8** (platform email), **G9** (encryption key), **G17** (audit design). See [Doc 11](../11-platform-gaps.md).

## Mode

**Planning only (2026-12-08).** No implementation until the plan is agreed and the Release column
is decided. Already created before the pause (kept, not run in Docker): `backend/` (Go API + worker
skeleton, health check, first migration, Dockerfile) and `frontend/` (Vite React status page). Both build.

## Conventions

- One file per step: `NN-short-name.md`. Never renumber a finished step; insert as `NNa` if needed.
- Every step has: Purpose · Demo reference · Depends on · Gaps to decide first · What we build · How (in order) · Client demo · Done when · Notes / decisions.
- Migrations: each module owns its own files and numbers them in the order they are written.
- Design changes go to `../` first, then the step file links to them.
