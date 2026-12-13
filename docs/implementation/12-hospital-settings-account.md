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
- [x] Every setting is branch-aware where the demo shows it.
- [x] Checklist items tick from real data, never by hand.
- [x] GSTIN and PAN are validated; bank details are encrypted and shown masked.

## Notes / decisions
- **G30 decided by the user (2026-12-12): manual KYC, no automatic bank check.**
  - Admin uploads on Account Details: PAN card, GST certificate (if a GSTIN), registration certificate, cancelled cheque or bank letter. PDF/JPG/PNG by content, 5 MB, private storage.
  - Each document is Pending until an Owner or Finance member marks it Verified or Rejected (reason required, shown to the admin) on the console Tenant page. Audited. It blocks nothing.
  - Bank account: encrypted, shown masked (last 4). A change asks for the password again, goes back to Pending and emails the admin. Checked by hand against the cheque. Penny-drop later, only with a payment gateway.

**12 plan (auto mode, 2026-12-12); tick as built.** New backend module `internal/settings` (H0); hospital route `/settings`, admin only until 04b roles (`Principal.Can` = admin).
- [x] 12a Settings page, built 2026-12-12 (demo pages-ops `renderSettings`, tabs: Hospital profile, Branches, Tax & billing, Hours & holidays, Security, Plan & modules):
  - Profile: legal name, clinical establishment reg. no., phone, email in `settings_profile`; address through `tenant` (it owns `tenants`); GSTIN read-only here (changed in 12c Account Details: one GSTIN, kept by `tenant`, it drives platform invoice tax); subdomain read-only; logo = theme (step 06).
  - Branches: through `tenant` Go functions (it owns `branches`); add area + main flag; add/edit/deactivate; `modules.RoomFor(Branches)`; the main branch can't be deactivated.
  - Tax & billing: `settings_tax_rules` (service type, HSN/SAC, GST %, editable; seeded with a common default list the admin must review), invoice prefix, rounding, FY start (`settings_billing`). Used by step 17; issued bills keep their own copy.
  - Hours & holidays per branch (`settings_hours`, `settings_holidays`).
  - Security (`settings_security`), each enforced, not just stored: idle sign-out minutes (5–60), single active session, second check for all staff on a new device (not only admins), password expiry days (0 = off), platform support access (approval / never; never refuses persona). IP allow list: later (needs trusted real-IP from Caddy, step 18).
  - Plan & modules: read-only from `modules.State`.
  - Setup checklist: `settings.Register(step{key, done func})` read by a dashboard card; ticks from real data.
  - **As built (12a):** migration 000024 (`settings_*`, `branches.area/main`, `one_main_branch`). Policy is read by `hospitalauth` through `Policies` (Redis 1 min, dropped on save): idle 5–30 (not 60: never longer than the platform's 30), staff second check, support never → `support_off`. Single session is always on (shown, not a switch). Password expiry → 04b (needs staff passwords). PUT security is `.Own()`; add `.Again()` when 12c builds hospital re-auth. Tax in basis points (`rate_bp`); "rate" typed as percent text. Tax step ticks on first save (`tax_reviewed_at`). Logo stays in the platform theme (step 06). Other modules add checklist steps with `Set.Register` (pass `*settings.Service`).
- [x] 12b Departments page (pages-care `renderDepartments`, `deptForm`): head of department, linked services; service tariffs with per-branch override and CSV import/export with a row-level error report. Built 2026-12-12.
  - **As built (12c):** migration 000026 (`settings_account`, `settings_kyc`, `settings_bank`; hms_app may update tenants' gstin/state/city/address). Org: legal name + reg no stay in `settings_profile`; GSTIN through `tenant.SetBuyer` (checksum, PAN inside, state code: `validate.GSTINChecks`). Contact: lines kept in `settings_account`, one-line address + city + state into `tenants` (state must match the GSTIN). Bank: `.Again().Own()`, sealed with `crypto.Box` owner `bank:<tenant>`, only last 4 shown/logged, back to Pending, every admin emailed. KYC: PUT `/account/kyc/{pan|gst|registration|cheque}` raw body (PDF/PNG/JPEG by content, 5 MB, `usage.Room`), old file removed after commit. Console: tab "KYC & bank", perm `kyc:verify` (Owner, Finance); review sends `seen` (uploadedAt/changedAt) → 409 `changed` if replaced; audited in both logs; a rejection emails the admins the reason. Hospital re-auth: POST `/auth/reauth` (password, 5 min, wrong ones count toward the lock); PUT `/settings/security` now `.Again()`. Checklist step `account` (PAN, address, bank, 3 papers sent; review blocks nothing). Not built: the demo's "Owner & security" and "Recent changes" cards (the Audit Log page covers changes).
  - **As built (12b):** migration 000025. Departments stay per branch (tenant functions in `tenant/departments.go`); head = an active hospital account (`hospitalauth.People`, no key into `users`). The demo's "Services offered" text field became a note linking to Settings › Service prices (no demo screen; built from the kit): a service is a tariff with a department, so the card's chips are real prices. Tariffs: `settings_tariffs` (code unique, paise, tax rule id) + `settings_tariff_prices` (branch's own price). Tax rules now keep their ids on save; one used by a price can't be removed (`tax_in_use`). CSV: `code,name,department,tax,price,price: <branch>`; ₹ text, never floats; 1 MB, 2000 rows; all or nothing; problems keyed `row.column`, first 100 shown; export escapes formulas. Checklist: `departments`, `fees`.
- [x] 12c Account Details (pages-admin `renderAccount`): PAN + GSTIN checks, billing address; manual KYC (G30 above) with the console review on the Tenant page; bank account encrypted and masked.
