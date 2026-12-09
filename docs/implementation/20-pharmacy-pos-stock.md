# 20 — Pharmacy: dispensing, counter (POS), stock and expiry (modules P1–P8)

## Purpose
Each hospital pharmacy is **one system with one login** (a counter account). It:
- receives prescriptions (typed or photographed) and dispenses them,
- sells over the counter at a fast POS,
- keeps **batch-wise stock in an append-only ledger** with expiry alerts and the Schedule H1 register.

This is the largest module in the demo.

**Demo reference:** Pharmacy › Counter (POS), Prescriptions, Stock, Sales & Slips; Administration › Pharmacies (`pages-shop.js`, `pages-pharmacy.js`).
**Design:** Doc 02 §E, Doc 08 §2 (P1–P8).
**Depends on:** 16 (prescriptions), 17 (payments, invoice templates).
**Gaps to decide first:** G33 (counter account and single session).

## What we build
- **Tables:**
  - `pharmacies` (per branch, counter account user, status),
  - `products` (medicine master: brand, generic/salt, form, strength, HSN, GST %, schedule H/H1/X, barcode, reorder level),
  - `suppliers`,
  - `stock_batches` (product, batch, expiry, MRP, cost, pharmacy),
  - `stock_movements` (**append-only ledger**: GRN, sale, return, transfer, adjust, write-off, count),
  - `grns`,
  - `pharmacy_sales` + lines,
  - `held_bills`,
  - `sale_returns` (credit notes),
  - `h1_register`,
  - `dispenses` (Rx → movements),
  - `credit_accounts` (khata, later).
- **Rules:**
  - stock = sum of the ledger, never a stored number,
  - **FEFO** (earliest expiry first) batch pick,
  - Schedule H/H1 needs prescriber details; H1 sales are written to the register,
  - a nightly ledger check is registered in System Check.
- **Screens:**
  - **POS:** barcode/keyboard-first, ↑↓ Enter, search by brand or salt, discounts, GST split, round-off, cash/UPI/card/credit, hold (F8) / charge (F9), returns.
  - **Rx queue:** incoming prescriptions, dispense, payment slip.
  - **Stock:** batches with expiry alerts, reorder list, receive stock (GRN), transfers, adjustments, stock count, return to supplier / write-off, ledger tab, H1 register CSV export.
  - **Admin Pharmacies:** add (creates the counter login), pause, compare sales.
- **Medicine master bulk upload** (CSV/Excel) and purchase orders: marked "not built" in the demo, so they come in the second half of this step.

## How (in order)
1. Medicine master + import.
2. Ledger + batches + GRN.
3. FEFO dispense from Rx.
4. POS + payments.
5. Returns.
6. Transfers, counts, write-offs.
7. H1 register.
8. Admin view.
9. Purchase orders + supplier dues.

## Client demo
Dr. Rao's prescription arrives at the Main Pharmacy. The pharmacist dispenses it, the earliest-expiry
batch is used, and the payment slip prints. A walk-in buys paracetamol by barcode at the POS. The
Ledger tab shows every batch balance adding up.

## Done when
- [ ] The ledger property test passes: any sequence of movements keeps balance = sum of movements, and stock never goes negative.
- [ ] A POS sale of 5 lines takes < 300 ms server time.
- [ ] The H1 register contains every H1 sale with prescriber and patient.

## Notes / decisions
