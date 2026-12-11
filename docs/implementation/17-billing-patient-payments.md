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
`invoice:show-diagnosis` · `payment:collect` · `payment:refund`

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
- [ ] The same webhook received twice records one payment.
- [ ] The day-end report equals the sum of the payment ledger.
- [ ] Gateway keys are never returned to the browser.

## Notes / decisions
- 2026-12-11: the biller selects both charges and printed details. Charges are separate from bills, so unselected ones are never lost.
