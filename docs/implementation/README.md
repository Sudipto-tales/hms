# HMS — Implementation Plan (index)

**What and why** live in [`../`](../README.md) (product and design decisions).
**How and in what order** live here. Each step file says:
- what the step is **for**,
- what gets built (tables, API, screens),
- **how**, in order,
- a **client demo** script,
- a **Done when** checklist.

Progress and step order: [STATUS.md](../STATUS.md).

- Architecture: [Doc 10](../10-system-architecture.md).
- Open gaps: [Doc 11](../11-platform-gaps.md).
- Demo screens → steps: [Doc 12](../12-demo-design-review.md).
- System Check: [Doc 13](../13-system-check.md).

**Scope (2026-12-08): hospitals only.** Clinic, medical shop and other categories stay in the
design docs and the data model (category column), but are built later. **Target: 20 hospitals.**

Stack (decided, [Doc 04](../04-tech-stack.md)): Go + Chi · React (Vite + TS) · PostgreSQL (RLS) ·
Redis · Asynq · Docker Compose · Hostinger KVM 2 VPS.

**Reference design:** the demo in `demo/`. Every screen in it is mapped to a step below (Doc 12 §3–4).

## Approach: module by module, platform first (changed 2026-12-10)

Each module brings **its own migrations, API, screens, tests and a demo**. Module rules, failure
isolation and the full order: [Doc 14](../14-module-architecture.md). This replaces the earlier
"platform and hospital tracks in parallel" plan.

```
A PLATFORM   00 ─▶ 01 ─▶ 02 ─▶ 03 ─▶ 05 ─▶ 04a ─▶ 06 ─▶ 07 ─▶ 08 ─▶ 09 ─▶ 10a ─▶ 10 ─▶ 11 ─▶ 26a
B RECORDS    12 departments ─▶ 04b staff & roles ─▶ 14 doctors ─▶ 21a beds ─▶ 13 patients
C DAILY WORK 15 ─▶ 15a items ─▶ 16 ─▶ 17 ─▶ 18 launch ─▶ 19 ─▶ 20a stock ─▶ 20 ─▶ 21 ─▶ 21b ─▶ 22 … 26
```

04a = hospital sign-in (Tenant Admin) · 04b = staff and roles · 10a = usage (new) · 21a = ward and
bed records · 26a = simple Deployments page · 15a / 20a / 21b = [Inventory](./20a-inventory.md). Where a step file's "Depends on" differs, Doc 14 wins.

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
| 15a | [Inventory: item list](./20a-inventory.md) | Medicines and items to pick from | 12 | (Pharmacy › Stock) | v1 | |
| 16 | [Consultations and prescriptions](./16-consultations-prescriptions.md) | Doctor's workspace, signed records, paper Rx | 15, 15a | Consultations, Prescriptions | v1 | |
| 17 | [Billing, bill builder, patient payments, gateways](./17-billing-patient-payments.md) | Choose charges and printed details; collect money; **MVP complete** | 13, 12 | Billing, Payments (4 tabs) | v1 | |
| 18 | [Hardening and first launch](./18-hardening-and-first-launch.md) | Safe for a real hospital | 11, 17 | — | v1 | |
| 19 | [Lab and radiology](./19-lab-radiology.md) | Orders → verified reports | 16, 17 | Laboratory, Radiology | v1.1 | |
| 20a | [Inventory: stock and purchase](./20a-inventory.md) | One stock system, central store | 15a | Pharmacy › Stock | v1.1 | |
| 20 | [Pharmacy, POS](./20-pharmacy-pos-stock.md) | Dispense, sell | 16, 17, 20a | Pharmacy (4 tabs), Pharmacies | v1.1 | |
| 21 | [IPD and emergency](./21-ipd-emergency.md) | Beds, admissions, triage | 13, 16, 17 | Bed Management, Emergency | v1.2 | |
| 21b | [Inventory: department use](./20a-inventory.md) | Wards and lab request and use items | 20a, 17, 21 | — | v1.2 | |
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

Milestones are reached in the Doc 14 order, so M2–M4 complete in phase A (staff permissions for M2
arrive in phase B).

## Before step 02 can start
1. Docker installed (step 00).
2. Gaps decided: **G3** (path prefix), **G8** (platform email), **G9** (encryption key), **G17** (audit design). See [Doc 11](../11-platform-gaps.md).

## Mode

**Building since 2026-12-11.** Progress is in [STATUS](../STATUS.md).

## Conventions

- One file per step: `NN-short-name.md`. Never renumber a finished step; insert as `NNa` if needed.
- Every step has: Purpose · Demo reference · Depends on · Gaps to decide first · What we build · How (in order) · Client demo · Done when · Notes / decisions.
- Migrations: each module owns its own files and numbers them in the order they are written.
- Design changes go to `../` first, then the step file links to them.
