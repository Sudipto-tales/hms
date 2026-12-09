# 17 — Billing, patient payments, gateways, invoice templates (module H5)

## Purpose
This step lets the hospital collect money:
- invoices built from consultations (and later lab, pharmacy and beds),
- cash, card or UPI at the counter, or online through the hospital's own gateway / payment link,
- receipts in the chosen design,
- audited refunds,
- the day-end collection report.

Together with steps 13–16 this completes the **MVP loop**.

**Demo reference:** Billing & Payments, Payments › Gateways / Payment Sheet / Payment Links / Invoice Template, floating Pay button, Accountant dashboard (Finance Desk, close day).
**Design:** Doc 02 §E.
**Depends on:** 13, 12 (tariffs, tax); 15 and 16 add invoice lines.
**Gaps to decide first:** G27 (patient gateways).

## What we build
- **Tables:**
  - `invoices` (number per branch per financial year, no gaps),
  - `invoice_lines` (item type, ref, qty, price, tax),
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
- **API:** invoice draft/issue/void, add line, collect payment, refund, receipts (PDF), day-end report and close, gateways CRUD + test, payment links create/send/cancel, webhook endpoint per gateway, payment sheet (fees, GST, net; CSV export).
- **Screens:**
  - billing list and invoice editor, collect-payment modal (cash with change, UPI QR, card, split),
  - refund flow,
  - day-end report,
  - gateway setup page,
  - payment links,
  - payment sheet,
  - invoice template picker with live preview,
  - floating Pay / Collect button on the patient profile.

## How (in order)
1. Invoice + line + payment model, number sequence, GST maths (same-state vs other-state from the hospital's GSTIN and the patient's address).
2. Hooks: completing a consultation (16) proposes a consultation line from the tariff.
3. Counter payments + receipts + templates (PDF in the worker).
4. Refunds + day closure.
5. Razorpay adapter + webhooks + payment links (sent via `notify`).
6. Payment sheet + export.

## Client demo
After Rahul's consultation, Amit opens the auto-drafted invoice (₹500 + GST) and collects by UPI
QR. The receipt prints in the "Modern" design. A second patient pays through a WhatsApp payment
link, and the webhook marks the invoice paid. At 8 pm Amit closes the day and the collection report
matches.

**This is the MVP milestone: book → see doctor → prescribe → pay.**

## Done when
- [ ] Invoice numbers have no gaps per branch per financial year (parallel test).
- [ ] The same webhook received twice records one payment.
- [ ] The day-end report equals the sum of the payment ledger.
- [ ] Gateway keys are never returned to the browser.

## Notes / decisions
