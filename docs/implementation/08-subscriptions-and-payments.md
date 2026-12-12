# 08 — Subscriptions, platform invoices, manual payments (module P3)

## Purpose
This is how HMS **gets paid**:
- a subscription runs for each hospital,
- GST invoices are issued,
- the hospital pays by bank transfer or UPI and uploads proof,
- Finance verifies it,
- access follows the subscription state (grace banner, Renew-only screen, staff lock-out).

Design: [Doc 08 §6–7](../08-platform-console.md).

**Depends on:** 06 (tenants with plans), 07 or the platform mailer (reminders), the file service from 06 (proofs).
**Gaps to decide first:** G11 (invoice rules), G14 (maker–checker with one Owner), G23 (reminder time zone).

## What we build

### Migrations
| File | Tables |
|---|---|
| `000015_subscriptions` | `subscriptions` (tenant, plan_version, cycle, status, started_at, renews_at, trial_ends_at), `subscription_events` |
| `000016_billing` | `platform_invoices` + `platform_invoice_lines` (number, FY, CGST/SGST/IGST, SAC 998314), `invoice_sequences` (per FY, locked with `SELECT … FOR UPDATE`, no gaps), `credit_notes`, `payment_accounts` (bank and UPI, encrypted), `payment_submissions` (utr, amount, paid_on, account, proof file, status, verified_by, verified_amount, approved_by), `tenant_credits` |

### Subscription state machine (`internal/subscription`)
`trial → active → due → grace (7 d) → expired → archived (90 d)`. A move happens only through
`Transition(ctx, sub, event, by, reason)`, which writes `subscription_events` and audit.

Daily Asynq cron (per tenant time zone):
- issue the invoice 15 days before renewal,
- send reminders at 15/7/3/1 days,
- move states,
- send the 90-day final notice.

### Access rule (middleware `subscriptionGate` on `/api/v1/app/*`)
| State | Tenant Admin | Staff |
|---|---|---|
| trial, active, due | everything | everything |
| grace | everything + a red banner | everything |
| expired | only `subscription/*`, `account/*` | 402 → the "contact your organisation" screen |

### Payment verification
Verify: enter the received amount.
- Equal to the invoice → paid.
- Less → partially paid; the subscription is not extended.
- More → the extra becomes a tenant credit.

When paid: `renews_at = max(today, renews_at) + cycle`, status active, receipt PDF emailed,
tenant cache cleared so modules unlock at once.

Guards:
- duplicate UTRs are flagged,
- maker–checker over ₹50,000 (G14),
- a verified payment is never edited; it can only be reversed with a credit note,
- changing a receiving account needs re-auth + an alert to all Owners.

### PDFs
Invoice and receipt PDFs are rendered in the worker (Go HTML template → `chromedp`, or
`gofpdf` / `maroto`) and stored in object storage.

### Screens
- **Console:** Subscriptions (state, days left, extend or change plan, the active switch with a reason), Payments verification queue, Receiving accounts, and the hospital's Subscription & payments tab.
- **Hospital app:** Subscription page (plan, usage, invoices, pay-to details with UPI QR, **submit proof**), grace banner, Renew-only screen, staff lock screen.

## How (in order)
1. Subscription tables + state machine + tests with a fake clock covering every state change.
2. Invoice numbering (no gaps, safe under parallel requests; there is a test for this) + GST maths (same state vs other state) + PDF.
3. Receiving accounts (encrypted, re-auth).
4. Proof upload + verification queue + maker–checker.
5. `subscriptionGate` middleware + the three tenant screens.
6. Daily cron + reminders via the platform channel.
7. Upgrade (once paid) and downgrade (at next renewal, after a usage check).

## Client demo
1. Sun's subscription ends in 3 days: the reminder is in Mailpit and the banner shows for the Tenant Admin.
2. Move the clock forward past grace: the Tenant Admin sees only the Renew screen, and Priya sees "contact your organisation".
3. The Tenant Admin uploads a UPI screenshot + UTR. Finance verifies ₹69,990, and the second approver signs off (over ₹50,000).
4. Sun unlocks at once. The GST invoice and receipt PDFs are in the hospital's Subscription page.

## Done when
- [ ] The state-machine tests cover every state change, including partial payment and overpayment. (08a: every clock and console change; payments in 08b)
- [x] Invoice numbers have no gaps under 50 parallel creates. (08a)
- [ ] Maker–checker can't be bypassed by the same user.
- [ ] Every money action is audited. (08a: invoices, switches, settings, reminders done; payments in 08b)

## Notes / decisions
**08a plan (auto mode, 2026-12-12); tick as built.** 08a = subscriptions, invoices, settings, gate, reminders. 08b = payments, receiving accounts, proofs, maker–checker (G14), credit notes, upgrade/downgrade billing, tenant credits.
- [x] Migrations 000014_platform_settings (singleton: seller legal name, GSTIN, state, address, invoice prefix), 000015_subscriptions (`subscriptions` one per hospital, `subscription_events` insert-only, `subscription_notices` = reminders sent), 000016_platform_invoices (`platform_invoices` + lines, `invoice_sequences` per prefix+FY; trigger: an issued invoice changes only status, amount paid, pdf key once).
- [x] States: trial/active → **due** when the invoice is issued (15 days before `renews_at`) → **grace** when `renews_at` passes → **expired** 7 days later → archived (Owner, after 90 days; final notice at 90). No trial: starts `active` with `renews_at` = start, so it is invoiced at once. Cycle missing (plan chosen in the console): yearly.
- [x] `internal/subscription`: pure `step(sub, now)` (table tests), `Run(ctx, now)` daily (Asynq cron 09:00 IST, G23), invoice issue (numbers `PREFIX/26-27/00042`, row lock via upsert, no gaps), GST 18% (CGST+SGST if buyer state code = seller's, else IGST; buyer code from GSTIN if any, else state), total rounded to the rupee with a Round off line, amount in words (lakh/crore), PDF with go-pdf/fpdf (core font, "Rs."), stored via `files` on first download or by the worker.
- [x] Reminders 15/7/3/1 days, grace, expired, final: platform mailer to the hospital's admins; once each (`subscription_notices`).
- [x] Gate in `hospitalauth.Guard`: subscription ended (expired/archived) → only routes marked `.Lapsed()` (auth/*, subscription/*) work; admin gets 402 `renew_only`, others 402 `subscription_ended`. `auth/me` carries `subscription` and, for staff, the admin's name and phone.
- [x] Console: Settings → Invoicing (Owner, password + code), Subscriptions page, hospital page "Billing" tab (state, events, invoices, switch off/on with reason, issue invoice now, send reminder). Switch on = Owner only until maker–checker (08b).
- [x] Hospital app: Subscription page (plan, renews, usage card, invoices + PDF), due/grace banner for the admin, Renew-only screen, staff "contact your organisation" screen.
- [x] Fix the flaky `console.test.tsx` "signed in elsewhere" test.
- Backend built and tested (`internal/subscription/*_test.go`). Lesson: read other modules (plan, buyer, admins) *before* locking a row; a locked transaction that asks the pool for a second connection deadlocks under load (the 50-at-once numbering test caught it).
- API: console `GET/PUT /settings/invoicing`, `GET /subscriptions`, `GET /tenants/{id}/subscription`, `POST …/subscription/{off,on,archive,remind}`, `POST /tenants/{id}/invoices`, `GET /tenants/{id}/invoices/{inv}/pdf` → `{url}`. Hospital (admins, works when ended): `GET /app/subscription`, `GET /app/subscription/invoices/{inv}/pdf`. `auth/me` has `subscription` {status, renewsAt, graceEndsAt, daysLeft} and, for staff when ended, `contact` {name, phone}. Errors: 402 `renew_only` (admin), 402 `subscription_ended` (staff).
- New permissions: `settings:manage`, `subscription:extend` (Owner only).
- 08a built 2026-12-12, `make check` green. Frontend: `modules/platform/billing/` (Subscriptions, Settings, the hospital page's Billing tab), `modules/hospital/subscription/` (page, Renew-only and staff screens, banner). `hospital.hooks.onEnded` re-reads `auth/me` when any call gets the 402, so the ended screen shows at once.
- **For 08b:** verify a payment = in one tx lock the subscription, mark the invoice `paid`/`partially_paid` (`paid_paise`; the trigger allows only status, paid, pdf key), then `move(..., Active, "paid", ..., next(max(today, renews), cycle))` and `forget`. The Renew panel's button (`hsub.renewPay`) and the plan tile "Pay by" become the pay-and-proof dialog (demo `openRenew`). Switch-on without payment: add maker–checker (G14) and give Finance `subscription:extend` behind it.
