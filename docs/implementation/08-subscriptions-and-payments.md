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
- [x] The state-machine tests cover every state change, including partial payment and overpayment. (08a: clock and console; 08b: payments)
- [x] Invoice numbers have no gaps under 50 parallel creates. (08a)
- [x] Maker–checker can't be bypassed by the same user. (API refuses, and a database CHECK on both tables)
- [x] Every money action is audited.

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

**08b plan (auto mode, 2026-12-12); tick as built.** Plan upgrade/downgrade billing moves to a new step **08c** (it changes how 05's plan change works; 08b is big enough).
- [x] Migration 000017_payments: `payment_accounts` (type bank/upi, label, masked, details sealed with the master key, active, is_default; one default, which must be active), `payment_rules` (singleton: maker_checker on/off), `payment_submissions` (number PAY-00001, tenant, invoice, utr, method, amount, paid_on, account, proof key, source tenant/console, status pending → verified / partial / approval / rejected, verified amount + date + account + by, approved by, reject reason; unique (tenant, utr) unless rejected; a decided row never changes: trigger), `tenant_credits` (insert-only ledger, + overpay, − applied), receipts on the submission (`receipt_number` from `invoice_sequences` prefix `<PREFIX>-RC`, pdf key).
- [x] Receiving accounts: Owner (`account:manage`) adds, makes default, switches active, each with password + code; every active Owner is emailed; audited. Finance and Owner see them (`account:view`). No editing: add a new one, switch the old off.
- [x] Hospital admin: `GET /app/subscription/pay` (open invoice balance, default + active accounts, UPI QR as PNG data URL), `POST /app/subscription/payments` (invoice, UTR 10–22 letters/digits, amount, paid on, account), `PUT …/payments/{id}/proof` (PNG, JPEG or PDF by content, 5 MB, once, while pending). Works when ended. List of own submissions with status and reason.
- [x] Console (`account:view` to see; `payment:verify` to act): Payments page (tiles, tabs, table, duplicate UTR flag), view proof (signed link), Record payment (UTR/cheque 6–22), Verify (amount received, credited on, account, "found in statement" tick), Reject (reason list + note; admins emailed), approvals list.
- [x] Verify: in one tx lock subscription + invoice; balance = total − paid. Received < balance → invoice `partially_paid`, no extension, admins told the balance. ≥ balance → `paid`, renews = next(max(today, renews), cycle), active, extra → credit. Receipt number at that moment; PDF on first download; email to admins with a link (the mailer has no attachments).
- [x] Maker–checker (G14): over ₹50,000 received, while on, verify → `approval`; another member with `payment:verify` (not the verifier, not the recorder) approves → applied as above; decline → back to pending. On by default; works only with 2+ active Owner/Finance members, else off with a warning on Payments. Owner can switch it off (password + code, audited, Owners emailed).
- [x] Switch-on without payment: while maker–checker works, Owner or Finance asks (`subscription:extend`, Finance added), another member approves. While it doesn't, Owner only, at once (as 08a).
- [x] Credits: shown on the Billing tab and the hospital page; on the next invoice issue, applied as a payment (method `credit`, no proof), same rules.
- [x] Screens: console Payments, Receiving accounts, Billing tab's payments list + Record payment; hospital Pay & submit proof dialog (Renew button, Pay invoice), submissions list.
- [x] Tests: every rule above, §2.1 per form, 50 parallel verifies of one submission apply once.
- 08b built 2026-12-12, `make check` green. Code: `internal/subscription/{accounts,payments,payhttp,receipt}.go`, migration 000017; frontend `modules/platform/billing/{PaymentsPage,AccountsPage,payments}.tsx`, `modules/hospital/subscription/PayDialog.tsx`.
- API: console `GET/POST /accounts`, `POST /accounts/{id}/{default,active}` (Owner, password + code), `PUT /settings/payments`, `GET /payments`, `GET /payments/{id}/proof`, `POST /payments/{id}/{verify,reject}`, `POST /approvals/{id}/{approve,decline}`, `POST /tenants/{id}/payments` (record), `GET /tenants/{id}/payments/{p}/receipt`; `POST …/subscription/on` answers 202 `{approval:true}` when it waits for a second person. Hospital (works when ended): `GET /subscription/pay`, `POST /subscription/payments`, `PUT /subscription/payments/{id}/proof` (raw body), `GET /subscription/payments/{id}/receipt`; `GET /subscription` has `payments`, `creditPaise`.
- Lock order everywhere: subscription → submission → invoice. Accounts and the team are read before any transaction (the hospital's connection can't read `payment_accounts`).
- Tests inject a fake `Team` (`world.s.Subs.Team`): the shared test database has many console members, so counting real ones makes maker–checker unpredictable.
- **For 08c (plan change billing):** upgrade = an invoice for the difference for the days left (G11), applied when paid (add a `pending_change` to the subscription and apply it in `apply` when that invoice is paid); downgrade = at the next renewal after a usage check. Today 05's plan change still applies at once.

**08c plan (auto mode, 2026-12-12); tick as built.** Plan change billing (G11 "proration on upgrade").
- [x] Rules, one pure function (`changeKind`): same plan and cycle → 409 `already_done`. Only while `trial` or `active` (renewal invoice not out yet); else 409 `change_wait`. Custom price on either side → applies at once, console only (hospital: 409 `custom_price`). Trial, or active but never paid (`renews_at` ≤ now, just started) → at once. Same cycle and dearer → **upgrade**: an invoice for the difference for the days left, applied when paid. Anything else (cheaper, equal, or a cycle switch) → **at renewal**: the next renewal invoice is priced by the new plan and cycle; applied when that invoice is paid.
- [x] Upgrade amount: taxable = round((new − old price, same cycle) × days left ÷ days in the current period), GST as usual, period today → renewal − 1 day, due in 7 days (or at renewal if sooner). Invoice `kind` = `upgrade` (migration: `platform_invoices.kind`, the one-per-period index only for `renewal`). Credit is used on it like any invoice. Paying it never extends the subscription.
- [x] Usage check (branches, logins vs. the new limits) on request, for every kind; again when the renewal invoice is issued: if it no longer fits, the change is cancelled, admins emailed, invoice at the current plan.
- [x] Migration 000018_plan_changes: one `pending` per hospital; from/to version and cycle, kind, upgrade/renewal invoice ids, who (console or hospital), status pending → applied / cancelled. Cancel only while no invoice is tied to it.
- [x] A pending upgrade still unpaid when the renewal invoice is issued: the renewal is priced by the new plan; paying either invoice applies it.
- [x] modules exports `Offers`, `Target`, `Fits`, `ApplyTx` (inside the caller's tx: no second connection), `Changed`; Billing gets version id and both prices. `POST /tenants/{id}/plan` moves to subscription (same URL and permission, optional `cycle`): 204 applied, 202 `{change}` pending. `GET /tenants/{id}/plan-change?planId&cycle` = quote; `DELETE /tenants/{id}/plan-change` = cancel. Hospital admin: `GET /subscription/plans`, `GET /subscription/plan-change?…`, `POST /subscription/plan-change`, `DELETE /subscription/plan-change`.
- [x] Emails to the hospital's admins: upgrade invoice issued, change scheduled, change cancelled by the usage check; the payment email says when the plan changed.
- [x] Screens: console Change plan dialog (cycle, quote, demo `change-plan`), Billing tab pending change + cancel; hospital Plans cards + Change dialog (demo `changePlan`, opens Pay for an upgrade), "Switch to monthly/yearly", pending note + cancel.
- [x] Tests: each rule, proration to the paisa, upgrade applies only after full payment (part payment doesn't), renewal priced by the new plan, usage cancel, cancel refusal, §2.1 per form, 8 parallel requests make one change.
- 08c built 2026-12-12, `make check` green. Code: `internal/subscription/{change,changehttp}.go`, `internal/modules/change.go`, migration 000018; frontend `ui/QuoteBox.tsx`, `modules/hospital/subscription/PlanCards.tsx`, the console's Change plan dialog in `tenants/TenantModules.tsx`.
- API: console `POST /tenants/{id}/plan` {planId, cycle?} (moved from modules, Owner + password/code) → 204 applied / 202 {kind, quote, change, invoiceId}; `GET /tenants/{id}/plan-change?planId&cycle` → quote; `DELETE /tenants/{id}/plan-change`. Hospital admin: `GET|POST|DELETE /subscription/plan-change`; `GET /subscription` has `offers`, `change`; invoices have `kind`. Errors: 409 `change_wait`, `change_pending`, `change_invoiced`, `over_limit`, `custom_price`, `already_done`.
- `apply` now: when an invoice is fully paid, the pending change tied to it (`upgrade_invoice_id` or `renewal_invoice_id`) is applied with `modules.ApplyTx` in the same tx; only `renewal` invoices extend the subscription, by the change's cycle. `forget` also bumps the module cache, so menus follow a paid upgrade at once.
- Lock order: subscription → submission → invoice → plan change.
