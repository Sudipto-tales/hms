# 12 — Demo design review: every screen, mapped to the build plan

The clickable demo (`demo/`, live at the GitHub Pages link in `demo/README.md`) is the **reference
design** for the real software. This doc lists every screen in it, says which implementation step
builds it, and records where the demo and the design docs disagree.

Reviewed 2026-12-10: `index.html`, `verify.html`, `dashboard.html`, `platform.html`,
`creation-flow.html`, `card.html` and `assets/*.js`.

## 1. Design system (to carry into the React app)

| Element | Demo | Real app |
|---|---|---|
| Styling | Tailwind (CDN), Inter font, teal primary, slate neutrals, rounded-xl cards, soft shadows | Tailwind **3.4.16**, the demo's version, so copied classes look identical (changed from v4, 2026-12-11). Primary/accent come from the tenant theme (CSS variables) |
| Icons | Lucide | `lucide-react` |
| Charts | Chart.js | Recharts or Chart.js (decide in step 13) |
| Dark mode | Class-based, remembered per browser | Same |
| Layout | Collapsible left sidebar (groups → items → children), top bar (search, branch switcher, notifications, messages, language, profile), breadcrumb + page title + actions | One shared `AppShell` component used by both apps (console and hospital) |
| Patterns | Status badges, KPI tiles, tables with row menus, modals, toasts, empty states, multi-step progress ("runSteps"), command palette (↑↓ Enter), first-run tour and hints | Built once as a component kit in step 02 (console) and reused everywhere |
| Language menu | Present (English + Indian languages) | i18n-ready strings from day one; translations later |

## 2. Sign-in screens (`index.html`, `verify.html`)

The demo's hospital sign-in is **more detailed than Doc 10**:

| Who | Demo behaviour |
|---|---|
| Staff | Password only → straight to the dashboard |
| Tenant Admin | Password, then a **second check only on a new device, and again every 30 days** ("trusted for 30 days") |
| Second check options | (a) **Scan a QR with the phone** → `verify.html` on the phone shows "Is this you signing in?" (device, place, time) → OTP by SMS → approve or "This wasn't me"; the link is single-use and expires in 2 minutes. (b) **Security question**. (c) **Email OTP** or (d) **WhatsApp OTP**, followed by an arithmetic captcha |
| Session | Stays signed in for 8 h |

→ Built in **step 04**. This replaces the G7 proposal (see Doc 11 G7, updated).

## 3. Hospital app (`dashboard.html`): menu → step

| Menu group | Screen (demo id) | What the demo shows | Step |
|---|---|---|---|
| Overview | Dashboard › Overview | KPI tiles, Admin setup checklist, charts, today's queue; **role dashboards** for Doctor (My Day), Receptionist (Front Desk), Accountant (Finance Desk, close day), HR, Employee home | 13 (shell + checklist), each module adds its tiles, 24 (role dashboards) |
| | Clinical Overview | Open encounters, top diagnoses, pending orders, critical results | 16 |
| | Analytics | Revenue by department, doctor productivity, dues, export | 24 |
| People | Staff & Users (list, add, roles & permissions) | Employee ≠ login ≠ role; job types suggest a role; logins sent by WhatsApp/email | 04 |
| | Doctors (list, schedules) | Specialty, registration no., fee, weekly slots, leave | 14 |
| | Patients (list, register) | MRN, identity, emergency contact & medical, insurance, **DPDP consent**, visit history, profile page, **health card + QR** | 13 (H1) |
| Care | Appointments (calendar, OPD queue) | Walk-in/phone/online, check-in, queue statuses, **waiting-room display**, reminders | 15 |
| | Departments | Per branch, head of department | 12 |
| | Consultations (EMR) | Vitals, notes, ICD-10, **sign the encounter**, **addendum**, version history | 16 |
| | Prescriptions | e-Rx + **paper Rx photo/scan/PDF**, saved to the patient and portal, sent to a chosen pharmacy | 16 |
| | Laboratory, Radiology | Orders, results with flags, verification, report ready, critical finding | 19 |
| | Pharmacy (POS, prescriptions, stock, sales & slips) | Barcode, FEFO batches, GST split, cash/UPI/card/credit, hold bills, returns, GRN, transfers, stock count, H1 register, ledger check | 20 |
| HR & Payroll | Attendance, Leave, Payroll, Shifts | Corrections, clash check, PF/ESI/TDS, payslips, swaps | 22 |
| Operations | Billing & Payments | Invoices from all services, refunds (separate permission), **day-end collection report** | 17 |
| | Bed Management | Ward/bed board, admit, transfer, discharge summary | 21 |
| | Emergency | Quick registration, triage, bay, alerts | 21 |
| Administration | Pharmacies | One login per pharmacy, pause, compare sales | 20 |
| | Communication | Channels and purpose routing (**tenant-side screen**) | 07 |
| | Settings | Profile, branches, departments, tax, tariffs, working hours, holidays, security policy | 12 |
| | Subscription | Plan, usage, GST invoices, renew + submit proof, **message credits** | 08 |
| | Account Details | PAN/GSTIN, billing address, **KYC documents**, **bank account with penny-drop** | 12 |
| | Payments (gateways, payment sheet, payment links, invoice template) | Razorpay/Stripe/Cashfree/PayU/PhonePe/Paytm, counter QR, fees/GST/net, settlements, 3 invoice designs | 17 |
| | Audit Log | Filters, export | 10 |
| My Work | My Attendance, My Leave, My Payslips | Employee self-service | 22 |
| Patient portal | Home, Appointments, Prescriptions, Health Card, Lab Reports, Bills | OTP sign-in, family members, book, pay online | 23 |
| Everywhere | Profile page, media storage, AI assistant, persona banner, notifications, messages | | 04 (profile), 09 (banner), 24 (assistant, media) |

## 4. Platform Console (`platform.html`): menu → step

| Group | Page | Step |
|---|---|---|
| Overview | Dashboard (live tenants, MRR, payments to verify, access requests, renewing in 7 days, **Needs attention** list, tenants by category, recent activity) | 10 |
| Tenants | All Tenants (grid/list, active switch with reason) · Add Tenant (wizard) · Tenant details | 03, 06 |
| | Setup Flows (designer, preview as tenant, tenants in setup, nudge) | 25 |
| Billing | Subscriptions · Payments (verify, second approval) · Receiving Accounts · Plans & Modules | 05, 08 |
| Support & Security | Access Requests · Platform Team · Audit Log | 09, 10 |
| Engineering | **System Check** (new, Doc 13) · System Map · Deployments (Owner/Developer only) | 11, 26 |

## 5. Creation flow (`creation-flow.html`)

The swimlane diagram (Platform Admin → System → Tenant Admin → Staff) is the end-to-end
acceptance test for the platform. It is written as the "platform core complete" demo in step 10:
Owner seeded → team → catalogue → money & setup flows → wizard → **provision** → first sign-in →
organisation setup → people & logins → go-live → daily records → invoice → proof → verify →
extended → reset / support.

## 6. Where the demo and the docs disagree (new gaps, also in Doc 11 §D)

| # | Demo | Docs | Proposal |
|---|---|---|---|
| G25 | Tenant Admin second check: new device or every 30 days; QR-to-phone, security question, email/WhatsApp OTP | Doc 10 designs only the platform login (TOTP every time) | Follow the demo for tenants (step 04). The platform keeps TOTP every time |
| G26 | The **Tenant Admin** edits Communication channels | Doc 07: the **Platform Admin** sets them at tenant creation | Both: the platform sets them in the wizard, and the Tenant Admin can edit them later with `channels:manage` (audited) |
| G27 | Tenant-side **patient payment gateways**, payment links, counter QR, payment sheet | Not in any design doc | New module in step 17. Gateway keys are encrypted like channel credentials |
| G28 | Subscription page offers **card / e-mandate auto-renew** and **proration** | Doc 08: manual payments only in v1, no proration (G11) | v1 = manual; card/e-mandate when the platform gateway arrives |
| G29 | **Message credits** (buy SMS/WhatsApp credits) | Doc 07 §7 mentions platform-shared credentials only | Credits only with platform-shared channels; later |
| G30 | Account Details: **KYC documents**, **bank penny-drop** | Not designed | Step 12; penny-drop through a payment-gateway API, later |
| G31 | Sessions last 8 h in the demo | Doc 10: 15 min idle for the platform | Platform stays 15 min. Tenant default 30 min idle / 12 h absolute (per-tenant setting) |
| G32 | AI assistant, media storage (Drive/OneDrive/Dropbox link), language menu | Not designed | Later (step 24); i18n-ready strings from the start |
| G33 | Pharmacy = **one login per pharmacy** (a shared account) | Doc 06 §3: one session per account | A pharmacy login is a "counter account": one session at a time still applies |
| G34 | Production region "ap-south-1 · Mumbai" on Deployments | Hostinger VPS | Show the real host and region |
