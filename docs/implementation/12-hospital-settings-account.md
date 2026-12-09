# 12 — Hospital settings, departments, account details (module H0)

## Purpose
Before any clinical work, the hospital needs its basic setup:
- profile and registration numbers,
- branches and departments,
- tax rules and the service price list,
- working hours and holidays,
- security policy,
- legal account details (PAN, GSTIN, KYC, bank).

This is also where the Tenant Admin's **setup checklist** starts ticking.

**Demo reference:** Settings, Departments, Account Details; the setup checklist on Dashboard › Overview.
**Depends on:** 04, 05.
**Gaps to decide first:** G30 (KYC / penny-drop), G15 (file uploads).

## What we build

### Tables (`settings_*`)
- `tenant_profile` (legal name, display name, registration numbers, address, contacts, logo is in the theme).
- `departments` (already in step 03; add head of department, linked services).
- `tax_rules` (GST slabs, HSN/SAC).
- `service_tariffs` (service, price, tax rule, per-branch override).
- `working_hours`, `holidays` (per branch).
- `security_policy` (staff second check on/off, idle timeout, password rules).
- `account_details` (PAN, GSTIN with format check, billing address).
- `kyc_documents` (file, type, status).
- `bank_accounts` (encrypted; penny-drop status later).

### API (`/api/v1/app/settings/*`, permission `settings:manage`)
profile · branches · departments · tax · tariffs (CSV import/export) · hours · holidays · security ·
account · kyc (upload) · bank.

### Screens
Settings tabs (Profile, Branches, Departments, Tax & tariffs, Hours & holidays, Security), Account
Details page, setup checklist card on the Tenant Admin dashboard (the fixed Hospital list from Doc
09 §1.2; each item is auto-detected as done by a rule).

## How (in order)
1. Tables + RLS + APIs + permission checks.
2. Tariff CSV import with row-level error report.
3. Setup checklist engine: `setup.Register(step{key, doneRule SQL, nav})`; the dashboard card reads it. Step 25 turns this into editable flows.
4. Account details + KYC upload; GSTIN state is used later for patient invoice tax (step 17).

## Client demo
A new Tenant Admin fills in the profile, adds Cardiology and Pediatrics, imports a tariff CSV, sets
hours. The checklist ticks each step automatically. Moving to another branch shows that branch's
hours and price overrides.

## Done when
- [ ] Every setting is branch-aware where the demo shows it.
- [ ] Checklist items tick from real data, never by hand.
- [ ] GSTIN and PAN are validated; bank details are encrypted and shown masked.

## Notes / decisions
