# 08 — Platform Console, Categories, Plans & Manual Payments

The **Platform Console** (`admin.hms.com`) is where the HMS company runs the
business: onboarding tenants, choosing their category, plan, modules and theme,
verifying payments by hand, and handling support access.

Demo: `demo/platform.html` (login `platform` / `Platform@123`, any 6-digit code).

---

## 0. Names (fixed from here on)

| Name in docs & UI | Who | Where |
|---|---|---|
| **Platform Admin** (platform team member) | The HMS company. The user calls this person the "superadmin". | `admin.hms.com` |
| **Tenant Admin** (hospital / clinic / shop owner) | The top account of **one** tenant. Called "Superadmin" in older docs (05, 06). | `sun.hms.com` |
| **Staff user** | Everyone else inside a tenant | `sun.hms.com` |

Platform users live in their **own table** (`platform_users`) and never inside a
tenant. Separate login page, **MFA required**.

---

## 1. Tenant categories

A tenant belongs to exactly **one category**. The category picks which plans and
modules can be offered, the default roles, the dashboard layout and the words used
("Patients" vs "Customers").

| Category | Who | Typical size | Home screen |
|---|---|---|---|
| **Clinic** | Single doctor, polyclinic, day-care | 1 branch, 2–30 staff | OPD queue + today's appointments |
| **Medical Shop** | Retail pharmacy / chemist, small chain | 1–5 counters | POS billing + stock alerts |
| **Hospital** | Multi-speciality, nursing home, chain | 1–20 branches, 30–2000 staff | The current Sun Hospital dashboard |

Categories can be extended later (Diagnostic Centre, Dental) without code changes:
a category is data (`categories` table) holding its plans, module list and seed
template.

### 1.1 Plans per category (starting proposal, prices + 18% GST)

| Category | Plan | Monthly | Yearly | Limits |
|---|---|---|---|---|
| Clinic | **Clinic Basic** | ₹1,499 | ₹14,990 | 1 branch · 5 logins · 10 GB |
| Clinic | **Clinic Plus** | ₹2,999 | ₹29,990 | 2 branches · 15 logins · 20 GB |
| Medical Shop | **Shop Lite** | ₹999 | ₹9,990 | 1 counter · 3 logins · 5,000 SKUs |
| Medical Shop | **Shop Pro** | ₹2,499 | ₹24,990 | 5 counters · 15 logins · unlimited SKUs |
| Hospital | **Hospital Standard** | ₹6,999 | ₹69,990 | 2 branches · 75 logins · 100 GB |
| Hospital | **Hospital Pro** | ₹9,999 | ₹99,990 | 5 branches · 150 logins · 200 GB |
| Hospital | **Enterprise** | Custom | Custom | Unlimited · dedicated DB · custom domain |

A plan is **versioned**: editing the price or modules creates `v2`. Existing
subscribers stay on the old version until renewal or a manual move.

### 1.2 Add-ons (sold on top of any plan)

Extra module (e.g. Lab for a Clinic), extra logins, extra branch, storage packs,
WhatsApp/SMS credit packs, custom domain. Add-ons are lines on the same invoice.

---

## 2. Module catalogue by category

Legend: ● included · ○ add-on · — not offered · **Built** = interactive in the
demo today · **Planned** = still to design/build.

| # | Module | Key features | Clinic | Shop | Hospital | Status |
|---|---|---|---|---|---|---|
| **Core (every tenant)** |
| C1 | Dashboard | Role-based KPIs, setup checklist, charts | ● | ● | ● | Built |
| C2 | Staff, Roles & Logins | Employees, job types, custom roles, permission picker, login issue/reset | ● | ● | ● | Built |
| C3 | Billing & Invoices | Invoices, receipts, invoice templates, GST | ● | ● | ● | Built |
| C4 | Payments | Gateways, payment sheet, payment links | ● | ● | ● | Built |
| C5 | Communication | Email/SMS/WhatsApp providers, purpose routing | ● | ● | ● | Built |
| C6 | Settings & Account | Profile, tax, account details, bank (penny-drop) | ● | ● | ● | Built |
| C7 | Subscription (tenant view) | Plan, usage, invoices, **renew & submit payment proof** | ● | ● | ● | Built (manual pay added) |
| C8 | Audit Log | Who did what, export | ● | ● | ● | Built |
| C9 | AI Assistant | Answers & navigation | ● | ● | ● | Built |
| **Clinical** |
| K1 | Patient Registry | MRN, search, identifiers, health card + QR | ● | — | ● | Built |
| K2 | Doctors & Schedules | Specialty, fee, weekly slots, leave | ● | — | ● | Built |
| K3 | Appointments / OPD | Calendar, queue, walk-in, reminders | ● | — | ● | Built |
| K4 | Consultations (EMR) | Vitals, notes, ICD-10, versioned | ● | — | ● | Built |
| K5 | Prescriptions | e-Rx, paper Rx scan, send to pharmacy | ● | ○ (receive only) | ● | Built |
| K6 | Patient Portal | OTP login, visits, reports, bills, pay online | ○ | — | ● | Built |
| K7 | Laboratory (LIS) | Orders, samples, results, verification | ○ | — | ● | Built (basic) |
| K8 | Radiology (RIS) | Imaging orders, reports | — | — | ● | Built (basic) |
| K9 | Teleconsultation | Video visit, e-Rx after call | ○ | — | ○ | Planned |
| **In-patient (Hospital only)** |
| H1 | Bed Management / IPD | Ward board, admit/transfer/discharge, discharge summary | — | — | ● | Built |
| H2 | Emergency | Quick register, triage, alerts | — | — | ● | Built |
| H3 | Nursing | Rounds, MAR (medication given), charts | — | — | ● | Planned |
| H4 | OT / Procedures | OT schedule, surgeon/anaesthesia notes, consumables | — | — | ● | Planned |
| H5 | Insurance & TPA | Pre-auth, claims, cashless, Ayushman/PM-JAY | — | — | ○ | Planned |
| H6 | Blood Bank | Donors, units, cross-match | — | — | ○ | Planned |
| H7 | Ambulance & Diet | Trips, diet orders | — | — | ○ | Planned |
| **Pharmacy / Medical Shop** |
| P1 | Pharmacy queue & dispensing | Rx received, dispense, payment slip | ○ | ● | ● | Built |
| P2 | Pharmacies (multi-counter) | One login per counter, pause, compare sales | — | ● | ● | Built |
| P3 | Medicine Master | Bulk CSV/Excel upload, generic/brand, HSN, GST %, schedule (H/H1/X) | — | ● | ● | Planned |
| P4 | POS Counter Billing | Barcode scan, walk-in sale without Rx, discounts, GST bill, returns | — | ● | ○ | Built |
| P5 | Purchase & Suppliers | Supplier list, purchase orders, GRN, purchase returns, supplier dues | — | ● | ○ | Planned |
| P6 | Stock & Expiry | Batch/expiry ledger, near-expiry & low-stock alerts, reorder level, stock audit | — | ● | ● | Built |
| P7 | Customer Credit (Khata) | Credit sales, dues, reminders | — | ○ | — | Planned |
| P8 | Schedule H/H1 Register | Statutory drug register, doctor & patient details per sale | — | ● | ● | Built |
| **Inventory** (base for Pharmacy; P3, P5 and P6 are parts of it) |
| V1 | Items & stock | P3 + P6, central store, transfers | — | ● | ● | Planned |
| V2 | Purchase & suppliers | P5 | — | ● | ○ | Planned |
| V3 | Department use | Requests, issue, use on patient | — | — | ○ | Planned |
| **HR & Admin** |
| A1 | Attendance | Check-in/out, corrections | ○ | ○ | ● | Built |
| A2 | Leave | Types, quotas, approvals | ○ | ○ | ● | Built |
| A3 | Payroll | Salary, PF/ESI/TDS, payslips | ○ | ○ | ● | Built |
| A4 | Shifts / Roster | Templates, weekly roster, swaps | — | ○ | ● | Built |
| A5 | Multi-branch | Branch switcher, branch-scoped data | ○ | ○ | ● | Built |
| A6 | Reports & Analytics | Revenue, footfall, doctor productivity, export | ○ | ● | ● | Built |

### 2.1 Which plan gets which module

| Module group | Clinic Basic | Clinic Plus | Shop Lite | Shop Pro | Hosp. Standard | Hosp. Pro / Ent. |
|---|---|---|---|---|---|---|
| Core (C1–C9) | ● | ● | ● | ● | ● | ● |
| K1–K5 | ● | ● | — | — | ● | ● |
| K6 Portal, K7 Lab | ○ | ● | — | — | ● | ● |
| K8 Radiology | — | — | — | — | ○ | ● |
| H1–H2 IPD, Emergency | — | — | — | — | ● | ● |
| H3–H4 Nursing, OT | — | — | — | — | ○ | ● |
| P1 Dispensing | ○ | ○ | ● | ● | ● | ● |
| V1 Items & stock (P3, P6) | — | — | ● | ● | ● (dispensing needs it) | ● |
| V2 Purchase (P5) | — | — | ● | ● | ○ | ● |
| V3 Department use | — | — | — | — | ○ | ● |
| P4, P8 POS, H1 register | — | — | ● (P4 basic) | ● | ○ | ● |
| A1–A4 HR & Payroll | — | ○ | — | ○ | ● | ● |
| A6 Reports | — | ● | ● | ● | ● | ● |

The Platform Admin can still **override** any module per tenant (beta access, a
deal). Overrides show as "Extra" on the tenant and on the invoice.

---

## 3. Platform Console — pages

| Page | What it does |
|---|---|
| **Sign in** | Username + password → 6-digit authenticator code. Locks after 15 min idle. |
| **Dashboard** | Active tenants by category, MRR, expiring in 7 days, payments waiting, access requests waiting, recent activity |
| **Tenants** | **Grid / List toggle** (remembered), search, filters (category, status, plan, subscription state), **Active switch → reason dialog** |
| **New Tenant wizard** | Category → Basics → Plan → Modules → **Theme** → Tenant Admin → Review & provision |
| **Tenant details** | Overview, Users, Modules, Theme, Subscription & payments, Security, Activity, Notes, Danger zone |
| **Subscriptions** | All subscriptions with state, renewal date, days left; **Active switch → reason dialog**; extend / change plan |
| **Payments** | Verification queue: proof submitted by tenants → **Verify** (amount, date, receiving account) or **Reject** (reason) |
| **Receiving Accounts** | Bank accounts & UPI IDs tenants pay into; default account; change needs re-auth |
| **Plans & Modules** | Plans per category with prices, limits and module matrix |
| **Access Requests** | Password-reset approvals (**5-min window**) and persona-access sessions |
| **Platform Team** | Members, platform roles, MFA status |
| **Audit Log** | Every platform action, filterable |
| **Announcements** *(planned)* | Maintenance banners to all/some tenants |
| **Settings** *(planned)* | Company GSTIN, invoice prefix, grace days, reminder schedule, reserved slugs |

### 3.1 Platform roles (more than one team member)

**Developer (G5, decided in step 10):** system map, alerts, deployments, and view (no patient data); no tenant or finance actions. Audit export: Owner only.

| Permission | Owner | Finance | Support | Viewer |
|---|---|---|---|---|
| Create / edit tenant, theme, modules | ● | — | — | — |
| Deactivate / reactivate tenant | ● | — | — | — |
| Plans & prices | ● | — | — | — |
| Verify / reject payments | ● | ● | — | — |
| Activate / deactivate subscription | ● | ● | — | — |
| Receiving accounts | ● (re-auth) | view | — | — |
| Approve password reset | ● | — | ● | — |
| Persona access | ● | — | ● | — |
| Platform team & roles | ● | — | — | — |
| View everything (no patient data) | ● | ● | ● | ● |

**Maker–checker** on payments: any verification above **₹50,000**, or any
manual extension without a payment, needs a **second** Owner/Finance member to
approve. The person who recorded it cannot approve it.

---

## 4. Tenant list — deactivate with reason

The **Active** switch on each card or row opens a dialog. It never turns the
tenant off straight away:

1. **Reason category** (required): Non-payment · Contract ended · Policy/ToS
   violation · Security incident · Tenant's own request · Other.
2. **Note** (required for "Other" and "Security incident").
3. **Notify Tenant Admin** by email/WhatsApp (on by default, off for security).
4. **Type the tenant slug** to confirm.
5. On confirm: `tenant.status = inactive`, all tenant sessions purged in real
   time (Doc 06 §4), a `tenant_status_events` row written.

**Reactivation also asks for a reason.** The card then shows
*"Deactivated by Ravi K. · 28 Nov · Non-payment"*.

Tenant deactivation ≠ subscription deactivation ≠ delete:

| Action | Who can sign in | Data |
|---|---|---|
| Subscription expired | Tenant Admin → Renew screen only; staff → "contact your organisation" | Kept |
| Tenant deactivated | Nobody (message: contact HMS support) | Kept |
| Delete (Owner only) | Nobody | Export offered → purged after 90 days |

---

## 5. Theme (Platform Admin only)

Only the **Platform Admin** edits a tenant's theme. The Tenant Admin sees it
but can't change it. They can ask for a change through support.

- Preset palettes (Teal, Ocean, Indigo, Rose, Amber, Emerald, Slate) or a custom
  primary + accent hex.
- Logo, favicon, login-page background, display name on the login page.
- Store **colour values only** (`primary`, `accent`); shades 50–900 are generated.
  No raw CSS is stored.
- **Contrast check (WCAG AA)**: white text on the primary colour must reach
  4.5:1, or the save is blocked.
- Live preview of the sidebar, buttons and login card. Light and dark mode come
  from the same values.
- Stored in `tenant_themes`. The tenant app loads it as CSS variables at sign-in.

---

## 6. Subscription lifecycle

```
trial ─▶ active ─▶ due (renewal date passed) ─▶ grace (7 days, still works + banner)
                                         └─▶ expired ─▶ (90 days) archived
          ▲                                     │
          └──────── payment verified ◀──────────┘
```

- Reminders to the Tenant Admin **15, 7, 3, 1 days** before the end, plus a banner
  for the Tenant Admin inside their dashboard.
- **Grace (7 days):** everything works, with a red banner for the Tenant Admin only.
- **Expired** — decided behaviour:
  - **Tenant Admin** signs in and sees only the **Renew subscription** screen
    (plan, amount due, pay-to accounts, submit payment proof) plus Account
    Details.
  - **All other staff** see: *"Your organisation's HMS subscription has ended.
    Please contact your administrator (name, phone) to renew."* No other screens.
  - **Patient portal** stays available read-only, so patients can still
    download their own reports (DPDP / patient safety).
  - No data is deleted. After 90 days a final notice is sent, and the Owner can archive.
- **Manual subscription switch** (Subscriptions page): turning it off asks for a
  reason like the tenant switch and moves the subscription to `expired`
  immediately. Turning it on asks for a reason + new end date (maker–checker if no
  payment is attached).
- **Upgrade:** applies once the difference is paid. **Downgrade:** applies at
  next renewal, after checking usage fits the new limits.

---

## 7. Manual payment flow (v1), gateway later

```
Platform issues invoice ─▶ Tenant pays bank/UPI ─▶ Tenant submits proof
 ─▶ "Pending verification" in Payments ─▶ Finance matches bank statement
 ─▶ Verify ─▶ invoice paid + subscription extended + receipt emailed
 └▶ Reject (reason) ─▶ tenant notified, can resubmit
```

1. **Invoice**: GST invoice, sequential number (`HMS/26-27/00042`), CGST+SGST
   for same state, IGST otherwise, SAC 998314.
2. **Pay-to details** shown to the tenant: the **default receiving account** (bank
   + UPI QR).
3. **Proof submitted by the Tenant Admin**: UTR/reference, amount, payment date,
   account paid into, screenshot/PDF.
4. **Verify** (Finance/Owner): enter the **amount actually received** and the
   credit date.
   - Equal → paid in full.
   - Less → *partially paid*; the subscription is **not** extended until the
     balance arrives.
   - More → credit kept for the next invoice.
5. **On verify**: `renews_at = max(today, renews_at) + cycle`, status `active`,
   receipt PDF, the tenant's sessions refreshed (modules unlock immediately).
6. **Guards**:
   - Duplicate UTR is flagged.
   - Verified payments can't be edited, only reversed with a credit note.
   - Maker–checker above ₹50,000.
   - Every action is audited.

### 7.1 Receiving accounts

- Bank account (holder, bank, masked number, IFSC, branch) and UPI IDs (VPA + QR).
- One **default**. Each account can be active or inactive. Chosen per invoice.
- Adding or changing an account requires **re-entering password + MFA** and alerts
  all Owners. Swapping the account is the most common fraud.
- Later: Razorpay/Cashfree auto-verification writes the same `payment` record
  with `verified_by = gateway`.

---

## 8. Password reset & persona access (summary)

Full rules in [Doc 06](./06-auth-and-access-flows.md). Console additions:

- **Access Requests inbox** with two tabs:
  - **Password resets**: Approve opens the **5-minute window** with a live
    countdown. Reject asks for a reason.
  - **Persona access**: needs the tenant's consent.
- **Persona access** needs a **reason** and re-entering MFA, and is **read-only by
  default** ("allow changes" is a separate tick).
  - It lasts **30 minutes**.
  - A banner *"You are viewing Sun Hospital as Dr. Anita Sen"* shows the whole time.
  - The tenant sees the session in their own audit log.

---

## 9. Tenant details page — what it shows

- **Overview**: category, plan, status, subscription end + days left, domain, owner
  contact, branches, created date, last activity, usage against limits.
- **Users**: total users, active, by role (Doctors, Nurses, Reception…), invited,
  disabled, Tenant Admin accounts, last sign-ins. **Counts only for patients**,
  never patient records (DPDP).
- **Modules**: plan modules + overrides with toggles.
- **Theme**: palette editor (Platform Admin only).
- **Subscription & payments**: history, invoices, proofs.
- **Security**: reset requests, persona consent, persona sessions, MFA status.
- **Activity**: status changes, plan changes, payments, support logins.
- **Notes**: internal notes the tenant never sees.

---

## 10. New tables

| Table | Scope | Key fields |
|---|---|---|
| `platform_users` | P | name, email, role, mfa_secret, status, last_login |
| `categories` | P | key, label, seed_template, default_modules |
| `plans` / `plan_versions` | P | category, price_m, price_y, limits, modules[], version |
| `tenant_themes` | T | primary, accent, logo_url, favicon_url, login_bg, updated_by |
| `tenant_module_overrides` | T | module_key, enabled, reason, billed |
| `tenant_status_events` | T | from, to, reason_code, note, by, at |
| `subscription_events` | T | type (activate/expire/extend/plan_change), reason, by, at |
| `platform_invoices` | T | number, period, lines, gst, total, status |
| `payment_submissions` | T | invoice_id, utr, amount, paid_on, account_id, proof_url, status, verified_by, verified_amount, approved_by |
| `payment_accounts` | P | type (bank/upi), details (encrypted), is_default, active |
| `access_requests` | T | type (reset/persona), status, window_expires_at, decided_by |
| `persona_sessions` | T | platform_user, target_user, reason, write_allowed, started, ended |
| `tenant_notes` | T | body, by, at (platform-only) |

---

## 11. Build order

1. Platform auth (login + MFA + roles) and platform audit log.
2. Categories, plans, plan versions and the module matrix.
3. Tenant wizard (with theme) and the onboarding engine per category.
4. Tenant list (grid/list, deactivate with reason) and Tenant details.
5. Subscriptions lifecycle (grace, expired screens on the tenant side).
6. Invoices, receiving accounts, payment proof and verification (maker–checker).
7. Access requests (reset window, persona access).
8. Medical Shop modules P3–P8 (the biggest missing feature block).
9. Announcements, platform settings, gateway auto-verification.
