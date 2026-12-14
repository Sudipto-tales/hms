# 17 — Billing, patient payments, gateways, invoice templates (module H5)

## Purpose
This step lets the hospital collect money:
- a **bill builder** that shows all of a patient's charges and lets the biller choose what goes on the bill (consultations first; lab, pharmacy, beds and items join as their steps are built),
- cash, card or UPI at the counter, or online through the hospital's own gateway / payment link,
- receipts in the chosen design,
- audited refunds,
- the day-end collection report.

Together with steps 13–16 this completes the **MVP loop**.

**Demo reference:** Billing & Payments, Payments › Gateways / Payment Sheet / Payment Links / Invoice Template, floating Pay button, Accountant dashboard (Finance Desk, close day).
**Design:** Doc 02 §E.
**Depends on:** 13, 12 (tariffs, tax); 15 and 16 add invoice lines.
**Gaps to decide first:** G27 (patient gateways), G35 (GST document type).

## The bill builder (decided 2026-12-11)

Whoever makes the bill sees **everything** for that patient and selects what is needed.

### Step 1: choose the charges
Every billable event posts a row in `charges`. The builder lists all of them, grouped by visit or
admission, with filters for date, department and status:

| Source | Details shown per row |
|---|---|
| Consultation | Doctor, department, date, fee or follow-up fee |
| Lab / radiology | Test, ordered by, status, price |
| Pharmacy / items used | Item, batch, expiry, HSN, quantity, MRP, discount, tax |
| Bed | Ward, bed, from–to, days × rate |
| Procedure / other | Service from the tariff, quantity, rate |
| Already billed | Bill number, paid / due (visible, can't be ticked again) |
| Advances and deposits | Receipt number, balance that can be used |

- Unbilled rows start **ticked**. The biller unticks what isn't needed now; totals update live.
- An unticked charge is **not lost**: it stays "unbilled", and the screen shows "₹X not on this bill".
- Removing a charge for good needs `charge:cancel` and a reason, and is audited.
- A manual line comes from the tariff. A changed price or a discount needs `invoice:discount` and a reason.

### Step 2: choose what prints
| Group | Can be ticked on or off |
|---|---|
| Patient | Age and sex, phone, address, MRN |
| Visit | Doctor, department, visit date, admission and discharge, ward and bed |
| Items | Full detail, grouped by department, or grouped by day; batch and expiry |
| Payment | Payment history, advances, insurer / TPA, UPI QR |
| Layout | Design (classic / minimal / modern), logo, signature, amount in words, footer |
| **Medical** | Diagnosis. **Off by default**: it is sensitive, and bills are shown to employers and insurers |

**Always printed (locked):** hospital name, address and GSTIN; bill number and date; patient name;
items or groups with amounts; discount, tax, total, paid and due; HSN/SAC and tax split on taxable lines.

Live preview beside the choices. Selections can be saved as a **preset** ("OPD short", "Insurance
full", "Discharge"); the Tenant Admin picks the hospital's default.

### Documents
| Document | Contains | Bill number |
|---|---|---|
| **Bill** | The ticked charges | Yes |
| **Interim bill** (admitted patients) | Charges so far, marked "Not final" | No |
| **Full statement** | Every charge, bill, payment and refund of the patient | No |
| Receipt / credit note | Payment or refund | Own series |

### Rules
- One charge can be on only one live bill (database unique index), so nothing is billed twice. A draft holds its charges; cancelling the draft releases them.
- Issuing saves a **snapshot** of lines and print choices, so a reprint is identical. Reprinting with different print choices is allowed and audited; amounts can't change.
- A wrong issued bill is corrected by a credit note, which makes its charges unbilled again.
- A discharge, or the day close, lists patients with charges still unbilled.
- A pharmacy counter sale makes its own bill at once, or goes to the patient's charges ("Add to patient bill"), never both.
- Selecting changes the bill, **never** the medical record.

### Permissions
`invoice:create` (build and issue) · `charge:add` · `charge:cancel` · `invoice:discount` ·
`invoice:show_diagnosis` · `payment:collect` · `payment:refund`

## What we build
- **Tables:**
  - `charges` (patient, visit, source module + reference (unique, so a re-sent event adds nothing), department, qty, rate, tax, status unbilled / drafted / billed / cancelled),
  - `advances`,
  - `print_presets`,
  - `invoices` (number per branch per financial year, no gaps),
  - `invoice_lines` (charge, item type, qty, price, tax), plus the print choices on the invoice,
  - `payments` (method, amount, reference, gateway ids),
  - `refunds` (reason, approved_by),
  - `day_closures`,
  - `tenant_gateways` (provider, mode test/live, keys encrypted, webhook secret),
  - `payment_links` (amount, invoice, expiry, status),
  - `invoice_templates` (classic / minimal / modern + options).
- **Rules:**
  - totals come from lines; money is never stored as a mutable balance (Doc 02 §G),
  - a paid invoice can't be edited, only credited,
  - refunds need `payment:refund` and are audited,
  - a closed day is locked.
- **Gateways:** an adapter interface like `notify`. v1 = **Razorpay** (+ UPI QR); the rest of the demo list (Cashfree, PayU, PhonePe, Paytm, Stripe) are adapters added later. Webhooks are verified by signature and are safe to receive twice.
- **API:** patient charges list, charge cancel, invoice draft/preview/issue/cancel draft/credit note, statement, print presets, add line, collect payment, refund, receipts (PDF), day-end report and close, gateways CRUD + test, payment links create/send/cancel, webhook endpoint per gateway, payment sheet (fees, GST, net; CSV export).
- **Screens:**
  - billing list and **bill builder** (above), collect-payment modal (cash with change, UPI QR, card, split),
  - refund flow,
  - day-end report,
  - gateway setup page,
  - payment links,
  - payment sheet,
  - invoice template picker with live preview,
  - floating Pay / Collect button on the patient profile.

## How (in order)
1. Charge + invoice + line + payment model, number sequence, GST maths (same-state vs other-state from the hospital's GSTIN and the patient's address).
2. Charge interface, received through the outbox: completing a consultation (16) posts a charge from the tariff. Then the bill builder, preview and presets.
3. Counter payments + receipts + templates (PDF in the worker).
4. Refunds + day closure.
5. Razorpay adapter + webhooks + payment links (sent via `notify`).
6. Payment sheet + export.

## Client demo
After Rahul's consultation, Amit opens the bill builder: consultation ₹500 and dressing ₹200 are
ticked. Amit unticks the dressing ("₹200 not on this bill"), hides the phone number, previews and
collects ₹500 by UPI QR. The dressing is still waiting for the next bill. The receipt prints in the "Modern" design. A second patient pays through a WhatsApp payment
link, and the webhook marks the invoice paid. At 8 pm Amit closes the day and the collection report
matches.

**This is the MVP milestone: book → see doctor → prescribe → pay.**

## Done when
- [ ] Two billers billing the same charge at once: only one succeeds.
- [ ] An unticked charge is still listed next time, and a cancelled one shows who and why.
- [ ] Locked details can't be hidden, through the screen or the API.
- [ ] A reprint matches the original, even after a tariff or template change.
- [ ] Diagnosis never prints unless it was ticked by someone with the permission.
- [ ] Invoice numbers have no gaps per branch per financial year (parallel test).
- [x] The same webhook received twice records one payment.
- [x] The day-end report equals the sum of the payment ledger.
- [x] Gateway keys are never returned to the browser.

## As built (17a)
- Migration 000038: `charges` (source consultation|tariff, `source_ref` unique per source, `visit_at`, status unbilled|billed|cancelled), `bill_sequences`, `bills` (frozen snapshot: header, choices, template, diagnosis), `bill_lines` (one charge on one bill: unique), `print_presets`. Triggers `bill_is_final`, `charge_rules`.
- Code `internal/billing`; module gate `billing` (built). Routes: `GET/POST /bills`, `GET /bills/{id}`, `POST /bills/{id}/reprint` (audited), `GET /billing/patients/{id}` (builder data), `GET /billing/services`, `POST /charges`, `POST /charges/{id}/cancel`, `POST /billing/presets`, `DELETE /billing/presets/{id}`, `PUT /billing/presets/{id}/default`.
- `billing.VisitDone` runs on `appointments.Service.OnComplete` (inside the completing transaction). Other steps add charges by inserting through billing's Go API (to add: `billing.Post(ctx, tx, Charge)` when lab/pharmacy arrive).
- Uses `settings.TariffAt/ConsultationTax/BillingOf/LetterheadOf`, `doctors.FeesOf`, `encounters.DiagnosisOf`, `patients.Get` (now with Address), `tenant.BranchesOf`, `tenant.Service.BuyerOf` (GSTIN).
- Frontend `modules/hospital/billing/` (`/billing`, `/billing/patient/:id`); templates `templates.tsx` (classic, minimal, modern from pages-invoice). `lib/print.ts` `printSheet`, `lib/money.ts` `amountInWords`.
- **17b:** payments ledger against `bills.total_paise`; status (due/partial/paid) computed from payments; credit note releases charges (needs a new bill_lines rule: the unique charge index must allow a credited line).

## As built (17b)
- Migration 000039: `charges.source` adds `rebill`; `doc_sequences` (receipt|refund|credit per branch per FY), `payments` (payment|refund, method cash|upi|card|other, number, IST `day`, client key), `credit_notes` (one per bill), `day_closures` (report snapshot, cash counted, note). Ledger rows are frozen by `bill_is_final`.
- Routes: `POST /bills/{id}/payments` (payment:collect), `POST /bills/{id}/refunds` and `POST /bills/{id}/credit` (payment:refund), `GET /billing/day?date=`, `POST /billing/day/close` (report:finance). All audited (`bill.paid`, `bill.refunded`, `bill.credited`, `billing.day_closed`); all idempotent by client key.
- Bill responses carry `paidPaise`, `refundedPaise`, `duePaise`, `status`, `creditNumber`, `payments[]` (code `payments.go` `ledger`). A bill-level advisory lock serialises money on one bill; a day lock serialises money against closing.
- Bills' `created_at` now comes from the app clock (so the day report and tests agree).
- Frontend `billing/pay.tsx`: CollectDialog, RefundDialog, CreditDialog, Ledger + receipt slip, DayDialog.

## As built (17c)
- Migration 000040: `payment_gateways` (provider razorpay|fake, mode, key hint, sealed keys, default, last webhook), `payment_links` (bill, amount, kind link|counter, ref, url, status pending→paid|cancelled, trigger), `payments` gains `gateway_id`, `gateway_ref` (unique), `link_id`, `fee_paise`, `fee_tax_paise`; `created_by` is empty for online payments.
- `providers.go`: `Gateway` adapter (Check, Create, Cancel), Razorpay over its REST API, a fake for local/tests; `signed` (HMAC-SHA256 hex). `billing.Open` now takes master keys and `*Gateways`.
- Routes: `GET /billing/gateways` (payment:collect), `PUT /billing/gateways/{provider}`, `POST …/default`, `POST …/off` (settings:manage, fresh password); `POST /bills/{id}/links`, `GET /billing/links[?bill=]`, `POST /billing/links/{id}/cancel` (payment:collect); `GET /billing/online?from&to` (report:finance).
- Gateway callers: new router area `/api/v1/hooks/{slug}` (`tenant.ByPath`), `POST /pay/{gateway}` webhook, `GET|POST /fake/{ref}` test checkout (local only). Audit: `gateway.saved/default/off`, `bill.link_created`, `bill.link_cancelled`, `bill.paid_online`.
- Frontend `billing/OnlinePages.tsx` (GatewaysPage, LinksPage, LinkDialog, LinkView with QR polling, SheetPage), `online.ts`; `lib/qr.ts` shared with the health card.

## Notes / decisions
- 2026-12-11: the biller selects both charges and printed details. Charges are separate from bills, so unselected ones are never lost.
