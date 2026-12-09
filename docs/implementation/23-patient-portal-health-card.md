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
- [ ] Penetration-style tests: a portal user can't read another patient by changing IDs.
- [ ] OTP abuse is rate-limited per phone and per IP.

## Notes / decisions
