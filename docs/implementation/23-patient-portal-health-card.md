# 23 — Patient portal (module K6)

## Purpose
Patients sign in with a mobile OTP and see **only their own** records:
- appointments (and book new ones),
- prescriptions and lab reports,
- the health card,
- bills, with online payment.

Family members can share one phone. The portal stays **read-only** when the hospital's subscription has expired (Doc 08 §6).

**Demo reference:** "View as Patient" (Home, My Appointments, Prescriptions, My Health Card, Lab Reports, Bills & Payments).
**Depends on:** 13, 15, 16, 17 (19 for reports).

## What we build
- **Realm:** a third realm, `patient`, with its own cookie (`hms_pp`), routes `/api/v1/portal/*`, OTP login (`notify`, purpose = otp), and a separate rate limit.
- **Tables:** `portal_accounts` (phone, verified), `portal_links` (account → patients, relation, approved), `portal_sessions`.
- **Rules:**
  - every query is filtered by the linked patients **and** the tenant (RLS + portal guard),
  - booking uses step 15 slots,
  - payment uses step 17 links,
  - read-only when the subscription has expired.
- **Screens:** OTP login, home (next appointment, dues, latest reports), my appointments + book, prescriptions, health card, lab reports (PDF download), bills + pay, family switcher.

## How (in order)
Realm + OTP → linking (automatic by registered phone + manual approval for family) → read screens → booking → payments → expired-subscription mode.

## Client demo
Rahul enters his phone number at `sun.<domain>/portal`, gets an OTP, sees his CBC report, and pays
his pending bill by UPI. His mother's record appears under the family switcher.

## Done when
- [x] Penetration-style tests: a portal user can't read another patient by changing IDs. (`TestCantReachOthers`)
- [x] OTP abuse is rate-limited per phone and per IP. (`TestCodes`)

## As built (23)
- Package `internal/portal`, migration 000050, module `portal`. Routes `/api/v1/portal/*`; cookie `hms_pp_<tenant>`; session realm `tenant:<id>:portal`, 30 minutes idle, 12 hours at most.
- `Guard` works out on **every request** whom the account may see: patients registered with that number now, plus family links the hospital approved. A changed number therefore ends access at once. Every `/p/{patient}/…` route passes it, and each module's query filters by the patient again.
- Other modules are read through their own functions only: `appointments/online.go`, `patients/portal.go`, `prescriptions/export.go`, `lab/portal.go`, `radiology/portal.go`, `billing/portal.go`. Only released reports come out.
- Codes: 5 minutes, 5 tries, a new one after 60 s; 3 per 15 minutes and 10 a day per number; 30 asks and 60 tries per 15 minutes per IP. An unknown number gets the same answer as a known one.
- Payment opens the step 17c gateway page; a bill becomes paid only through the ledger. The gateway returns to `/portal/bills?back=1`.
- Subscription ended: reading works, every change is refused, and the pages hide the buttons.
- Codes use the hospital's own message template `portal_code` (purpose OTP). Local only: they go to Mailpit, to `<10 digits>@portal.local`.
- Staff: `/patient-portal` (Portal Requests), permission `portal:approve`.
- Screens in `frontend/src/modules/portal`; `usePerson()` is whose records are on screen, and choosing someone else starts the page afresh.

## Notes / decisions
