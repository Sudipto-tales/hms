# 20a — Inventory (steps 15a, 20a and 21b)

## Purpose
One stock system for the whole hospital: medicines, surgical items, lab reagents, linen and
stationery. Pharmacy (step 20) is built on top of it. Decided 2026-12-11.

It is one module (`internal/inventory`) delivered in three steps:

| Step | Part | Built when | Depends on |
|---|---|---|---|
| **15a** | Item list | Before prescriptions (16), so doctors pick medicines from the list | 12 |
| **20a** | Stock and purchase | Before pharmacy (20) | 15a, 12 |
| **21b** | Department use | After admissions (21) | 20a, 17, 21 |

**Demo reference:** Pharmacy › Stock (items, expiry, reorder, ledger, count) in `pages-shop.js`. Central
store, purchase orders and department use have no demo screen; they reuse the same design.
**Not included:** equipment (ventilators, X-ray). It needs service dates and warranty, so it becomes its own module later.

## How stock moves
```
Supplier ─▶ purchase order ─▶ receive (GRN) ─▶ CENTRAL STORE ─┬─▶ pharmacy ─▶ sold / dispensed
                                             (per branch)     ├─▶ ward / ER ─▶ used on a patient
                                                              └─▶ lab ─▶ reagents used
```
A hospital without a central store receives straight into its pharmacy.

## What we build

### Tables
| Step | Tables |
|---|---|
| 15a | `items` (kind: medicine / consumable / reagent / linen / other; generic, form, strength, HSN, tax rule, schedule, barcode, base unit, batch-tracked, chargeable), `item_units` (box → strip → tablet), `item_categories` |
| 20a | `stock_locations` (branch; store / pharmacy / ward / lab), `location_items` (reorder level per place), `stock_batches` (batch, expiry, cost, MRP, supplier), `stock_movements` (append-only ledger), `stock_balances`, `stock_transfers`, `stock_counts`, `suppliers`, `purchase_orders`, `grns`, `supplier_returns`, `supplier_payments` |
| 21b | `item_requests` + lines, `item_usages` (department, patient optional, charge reference) |

### Rules
1. **Stock is never edited.** Every change is a ledger row: what, how many, where, who, when, why.
2. `stock_balances` is a **cached total**, updated in the same transaction as the ledger. A row lock plus `CHECK (qty >= 0)` stops two counters selling the last strip. A nightly System Check rebuilds it from the ledger and compares.
3. **Earliest expiry first.** Expired stock can't be sold or issued; it can only be returned or written off.
4. Quantities are stored in the base unit (tablet, piece); screens convert to strips and boxes.
5. **A transfer has two sides:** sent, then received. A shortage is recorded, not hidden.
6. **A patient is charged on use, not on issue,** so sending items to a ward never bills anyone. Each use posts one charge (step 17).
7. **Batch recall:** one search shows where a batch is now and which patients received it.
8. Purchase orders above a limit the hospital sets need approval by someone other than the creator. The same applies to write-offs and stock-count differences.

### Permissions
`item:manage` · `stock:view` · `stock:receive` · `stock:transfer` · `stock:adjust` · `stock:approve` ·
`purchase:create` · `purchase:approve` · `supplier:pay` · `item:request` · `item:issue` · `item:use`

### Screens
- **15a:** item list, item form, CSV/Excel upload with a per-row error report.
- **20a:** stock by place, batches and expiry, reorder list → draft purchase order, receive, transfer, adjust, stock count, ledger, suppliers and dues, stock value report.
- **21b:** ward/lab request, store issue queue, "use on patient" from the bed board or lab worklist, usage by department.

## How (in order)
1. **15a:** items, units, upload, search interface for step 16.
2. **20a:** ledger + balances with the parallel-sale test first → receive → transfers → counts, write-offs → suppliers, purchase orders, dues → alerts and the nightly check.
3. **21b:** requests → issue → use on patient → charge → usage report.

## Client demo
- **15a:** upload 200 medicines from Excel; a doctor finds one while prescribing.
- **20a:** low stock suggests an order; approve it, receive it, send half to the pharmacy, and the ledger shows every step.
- **21b:** Ward B asks for 50 gloves, the store issues them, a nurse uses 2 on Rahul, and only those 2 appear among his charges.

## Done when
- [x] Two parallel sales of the last unit: exactly one succeeds. (20a: two parallel transfers of the last unit, `TestLastUnitOnce`; sales reuse `Apply` in 20)
- [x] Any sequence of movements keeps balance = ledger total, never below zero. (`TestLedgerProperty`, nightly reconcile)
- [x] Expired stock can't leave except as a return or write-off. (`TestExpired`)
- [x] Re-sending the same "use" adds one charge, not two. (21b: `TestAskIssueUse`, four at once in `TestLastPieceOnce`)
- [x] Batch recall lists every patient who received the batch. (`TestRecall`; patients appear once 20/21b write `patient_id` movements)
- [x] With Inventory off: doctors can still prescribe (free text); pharmacy sales and issues show "temporarily unavailable". (one gate for all; `TestModulesOff` in `internal/deptuse`)

## As built (15a)
- Tables `items`, `item_units`, `item_categories` (migration 000035). `items.search` is the lower-cased name, generic, maker, code, barcode, strength.
- For step 16: `inventory.Search(ctx, tx, q, kind, limit)` and `inventory.Get(ctx, tx, id)` inside the caller's `db.InTenant`; `Item.Rx()` says a prescription is needed. Check `inventory` is on before offering the list; off → free-text medicine.
- Routes: `GET /items` (q, kind, rx, status; 300 a page), `GET|POST /items.csv`, `POST /items` (client `key`), `PUT /items/{id}` (`version`), `PUT /items/{id}/active`, categories.
- Screen: `/items` (`ItemsPage.tsx`); demo `tabItems` columns without stock, batches and value (20a adds them).

## As built (20a)
- Migration 000044. Ledger: `stock_movements` (append-only, GRANT SELECT/INSERT), cache `stock_balances` (`qty >= 0`). Every change goes through `inventory.Apply(ctx, tx, Move)`; `inventory.FEFO(ctx, tx, place, item, qty, now)` picks batches earliest-expiry first and skips expired. Steps 20/21b: call these inside the caller's `db.InTenant`, set `PatientID` on sales/issues, kinds to add there.
- Routes: `/stock/places`, `/stock/limits`, `/stock?place=`, `/stock/ledger`, `/stock/values`, `/stock/recall?batch=`, `/stock/grns`, `/stock/transfers`, `/stock/adjustments` (+approve/reject), `/stock/returns`, `/suppliers` (+payments), `/purchase-orders` (+submit/approve/cancel). Every POST takes a client `key`.
- Screens: `/stock` (demo pages-shop tabs Items, Expiry, Reorder, Ledger, Count + Transfers, Adjustments), `/purchase`, `/suppliers`, `/stock/places` (kit-built).
- Nightly `inventory:reconcile` → `stock_reconcile` → System Check hospitals "stock" fail.

## As built (21b)
- Package `internal/deptuse`, module `department_use`, migration 000047. Tables `item_requests` + `item_request_lines`, `item_issues` (one per stock transfer), `item_usages` + `item_usage_lines` (one line per batch).
- A department is a stock place of kind ward or lab; it asks a store or pharmacy, at any branch. Nothing links a ward (21a) to its stock place: the bed board picks the place with the ward's name.
- Issue = `inventory.Send` (earliest expiry first), received with `inventory.Take`; the stock page's transfers use the same two. Part issues keep the request open; the store can close the rest with a reason.
- Use = ledger kind `use`, charge source `item_use` at batch MRP through `billing.PostPriced`, one per batch line. Not charged: no patient, item not chargeable, MRP 0 (the screen says so), Billing off.
- Reverse = `use_return` + `billing.Withdraw`; refused once billed. Patient merge: mover `department use`; a merged record can't be used (`patients.Summary.Merged`).
- Routes `/department/…`: places, shelf, requests (+cancel, issue, decline), issues/{id}/receive, usages (+reverse), report. Perms `item:request`, `item:issue`, `item:use`; report `stock:view`.
- Screens: `/department` (kit-built), "Use items" on the bed board and lab worklist.

## Notes / decisions
- Equipment: separate module, later.
