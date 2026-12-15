# 20 — Pharmacy: dispensing and counter (POS) (modules P1, P2, P4, P7, P8)

## Purpose
Each hospital pharmacy is **one system with one login** (a counter account). It:
- receives prescriptions (typed or photographed) and dispenses them,
- sells over the counter at a fast POS,
- keeps the Schedule H1 register,
- takes all stock from **Inventory** ([step 20a](./20a-inventory.md)): items, batches, receiving, transfers, counts and suppliers live there.

This is the largest module in the demo.

**Demo reference:** Pharmacy › Counter (POS), Prescriptions, Stock, Sales & Slips; Administration › Pharmacies (`pages-shop.js`, `pages-pharmacy.js`).
**Design:** Doc 02 §E, Doc 08 §2 (P1–P8).
**Depends on:** 15a and 20a (inventory), 16 (prescriptions), 17 (charges, payments, invoice templates).
**Gaps to decide first:** G33 (counter account and single session).

## What we build
- **Tables:**
  - `pharmacies` (per branch, counter account user, stock location, status),
  - `pharmacy_sales` + lines,
  - `held_bills`,
  - `sale_returns` (credit notes),
  - `h1_register`,
  - `dispenses` (Rx → inventory movements),
  - `credit_accounts` (khata, later).
- **Rules:**
  - every sale, return and dispense moves stock through Inventory, which picks the earliest expiry (FEFO),
  - a sale makes its own bill or goes to the patient's charges (step 17), never both,
  - Schedule H/H1 needs prescriber details; H1 sales are written to the register.
- **Screens:**
  - **POS:** barcode/keyboard-first, ↑↓ Enter, search by brand or salt, discounts, GST split, round-off, cash/UPI/card/credit, hold (F8) / charge (F9), returns.
  - **Rx queue:** incoming prescriptions, dispense, payment slip.
  - **Stock tab:** the Inventory screens, limited to this pharmacy; H1 register CSV export.
  - **Admin Pharmacies:** add (creates the counter login), pause, compare sales.

## How (in order)
1. Dispense from Rx.
2. POS + payments.
3. Returns.
4. H1 register.
5. Admin view.

## Client demo
Dr. Rao's prescription arrives at the Main Pharmacy. The pharmacist dispenses it, the earliest-expiry
batch is used, and the payment slip prints. A walk-in buys paracetamol by barcode at the POS. The
Ledger tab shows every batch balance adding up.

## Done when
- [x] A sale and its stock movement are saved together or not at all.
- [x] A POS sale of 5 lines takes < 300 ms server time.
- [x] The H1 register contains every H1 sale with prescriber and patient.

## Notes / decisions

## As built (20)
- Migration 000045: `pharmacies` (place, counter login, active/paused), `pharmacy_sequences` (PHB, PCN), `rx_sends`, `pharmacy_sales` + `pharmacy_sale_lines` (per batch), `pharmacy_payments` (payment/refund), `sale_returns` + lines, `held_bills`, `h1_register`. Ledger kinds `sale`, `sale_return`; charge source `pharmacy`. Sales, lines, payments, returns, register: append-only.
- Code `internal/pharmacy` (`money.go` table-tested). Uses `inventory.PlaceOf/BatchOf/Shelf/ShelfOf/FEFO/Apply`, `prescriptions.Get/Waiting/MarkSent/MarkDispensed`, `billing.PostPriced/Withdraw`.
- Routes (module dispense): `/pharmacy/counters`, `/pharmacies` (+PUT, pause (re-auth), resume), `/pharmacy/open?branch=`, `/pharmacy/queue`, `/pharmacy/rx/{id}` (+send, dispense), `/pharmacy/sales[/{id}]`; (pos) `/pharmacy/shelf?q=|ids=`, POST `/pharmacy/sales`, `/pharmacy/held`, `/pharmacy/sales/{id}/returns`; (schedh) `/pharmacy/h1[?format=csv]`.
- Screens `modules/hospital/pharmacy/`: `/pharmacy` (POS), `/pharmacy/queue`, `/pharmacy/sales` (+H1 tab), `/pharmacies`. Prescriptions list has a Send button.
- **For 21b/24:** a sale with a patient sets `patient_id` on its ledger rows (recall). Pharmacy money is outside Billing's day close.
