-- Step 20a: stock. The ledger rows and balances change only through Move (ledger.go).

-- name: Limits :one
SELECT COALESCE((SELECT po_limit_paise FROM inventory_settings WHERE tenant_id = current_tenant_id()), 5000000)::bigint AS po_limit_paise,
       COALESCE((SELECT adjust_limit_paise FROM inventory_settings WHERE tenant_id = current_tenant_id()), 200000)::bigint AS adjust_limit_paise;

-- name: SaveLimits :exec
INSERT INTO inventory_settings (tenant_id, po_limit_paise, adjust_limit_paise, updated_at) VALUES (current_tenant_id(), $1, $2, $3)
ON CONFLICT (tenant_id) DO UPDATE SET po_limit_paise = EXCLUDED.po_limit_paise, adjust_limit_paise = EXCLUDED.adjust_limit_paise, updated_at = EXCLUDED.updated_at;

-- name: NextNo :one
INSERT INTO stock_sequences (tenant_id, kind, last) VALUES (current_tenant_id(), $1, 1)
ON CONFLICT (tenant_id, kind) DO UPDATE SET last = stock_sequences.last + 1
RETURNING last;

-- name: Locations :many
SELECT * FROM stock_locations WHERE tenant_id = current_tenant_id() ORDER BY active DESC, lower(name);

-- name: Location :one
SELECT * FROM stock_locations WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LocationByKey :one
SELECT * FROM stock_locations WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddLocation :one
INSERT INTO stock_locations (tenant_id, branch_id, name, kind, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5) RETURNING *;

-- name: EditLocation :one
UPDATE stock_locations SET name = $2, active = $3 WHERE tenant_id = current_tenant_id() AND id = $1 RETURNING *;

-- name: StockOfLocation :one
SELECT COALESCE(sum(qty), 0)::bigint FROM stock_balances WHERE tenant_id = current_tenant_id() AND location_id = $1;

-- name: ReorderLevels :many
SELECT * FROM location_items WHERE tenant_id = current_tenant_id() AND location_id = $1;

-- name: SetReorder :exec
INSERT INTO location_items (tenant_id, location_id, item_id, reorder_level) VALUES (current_tenant_id(), $1, $2, $3)
ON CONFLICT (tenant_id, location_id, item_id) DO UPDATE SET reorder_level = EXCLUDED.reorder_level;

-- name: ClearReorder :exec
DELETE FROM location_items WHERE tenant_id = current_tenant_id() AND location_id = $1 AND item_id = $2;

-- name: StockItems :many
-- Every active item with its reorder level at the place; stock comes from Balances.
SELECT i.id, i.code, i.name, i.kind, i.generic, i.manufacturer, i.form, i.strength, i.schedule, i.base_unit, i.batch_tracked, i.gst_bp,
       COALESCE(li.reorder_level, 0)::bigint AS reorder_level
FROM items i
LEFT JOIN location_items li ON li.tenant_id = i.tenant_id AND li.location_id = @location_id AND li.item_id = i.id
WHERE i.tenant_id = current_tenant_id() AND i.active
ORDER BY i.name, i.code;

-- name: Balances :many
-- Batches with stock at one place, earliest expiry first.
SELECT b.location_id, b.batch_id, b.item_id, b.qty, x.batch_no, x.expiry, x.cost_e4, x.mrp_e4, x.supplier_id, x.created_at,
       COALESCE(s.name, '')::text AS supplier
FROM stock_balances b
JOIN stock_batches x ON x.tenant_id = b.tenant_id AND x.id = b.batch_id
LEFT JOIN suppliers s ON s.tenant_id = x.tenant_id AND s.id = x.supplier_id
WHERE b.tenant_id = current_tenant_id() AND b.location_id = @location_id AND b.qty > 0
  AND (@item_id::uuid = '00000000-0000-0000-0000-000000000000' OR b.item_id = @item_id::uuid)
ORDER BY b.item_id, x.expiry NULLS LAST, x.created_at, x.id;

-- name: AddToBalance :one
-- The row lock taken here is what makes two counters selling the last strip wait for each other;
-- the CHECK (qty >= 0) refuses the second.
INSERT INTO stock_balances (tenant_id, location_id, batch_id, item_id, qty) VALUES (current_tenant_id(), $1, $2, $3, $4)
ON CONFLICT (tenant_id, location_id, batch_id) DO UPDATE SET qty = stock_balances.qty + EXCLUDED.qty
RETURNING qty;

-- name: AddMovement :exec
INSERT INTO stock_movements (tenant_id, at, location_id, batch_id, item_id, qty, balance_after, kind, ref_type, ref_id, ref_no, note, patient_id, by_user)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: Ledger :many
SELECT m.*, i.name AS item_name, x.batch_no
FROM stock_movements m
JOIN items i ON i.tenant_id = m.tenant_id AND i.id = m.item_id
JOIN stock_batches x ON x.tenant_id = m.tenant_id AND x.id = m.batch_id
WHERE m.tenant_id = current_tenant_id() AND m.location_id = @location_id
  AND (@kind::text = '' OR m.kind = @kind::text)
  AND (@q::text = '' OR strpos(lower(i.name), @q::text) > 0 OR strpos(lower(x.batch_no), @q::text) > 0 OR strpos(lower(m.ref_no), @q::text) > 0)
ORDER BY m.at DESC, m.id LIMIT @lim;

-- name: Mismatches :one
-- Balances that differ from their ledger total, and ledger totals with no balance row.
SELECT count(*)::int FROM (
    SELECT b.location_id, b.batch_id FROM stock_balances b
    LEFT JOIN (SELECT location_id, batch_id, sum(qty) AS total FROM stock_movements WHERE tenant_id = current_tenant_id() GROUP BY 1, 2) m
      ON m.location_id = b.location_id AND m.batch_id = b.batch_id
    WHERE b.tenant_id = current_tenant_id() AND b.qty <> COALESCE(m.total, 0)
    UNION ALL
    SELECT m.location_id, m.batch_id FROM stock_movements m
    WHERE m.tenant_id = current_tenant_id()
      AND NOT EXISTS (SELECT 1 FROM stock_balances b WHERE b.tenant_id = m.tenant_id AND b.location_id = m.location_id AND b.batch_id = m.batch_id)
    GROUP BY 1, 2 HAVING sum(m.qty) <> 0
) d;

-- name: SaveReconcile :exec
INSERT INTO stock_reconcile (tenant_id, checked_at, mismatches) VALUES (current_tenant_id(), $1, $2)
ON CONFLICT (tenant_id) DO UPDATE SET checked_at = EXCLUDED.checked_at, mismatches = EXCLUDED.mismatches;

-- name: Reconciled :one
SELECT * FROM stock_reconcile WHERE tenant_id = current_tenant_id();

-- name: Batch :one
SELECT * FROM stock_batches WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: BatchesByNo :many
SELECT x.*, i.name AS item_name, COALESCE(s.name, '')::text AS supplier
FROM stock_batches x
JOIN items i ON i.tenant_id = x.tenant_id AND i.id = x.item_id
LEFT JOIN suppliers s ON s.tenant_id = x.tenant_id AND s.id = x.supplier_id
WHERE x.tenant_id = current_tenant_id() AND x.batch_no = $1
ORDER BY x.created_at;

-- name: WhereBatches :many
SELECT * FROM stock_balances WHERE tenant_id = current_tenant_id() AND batch_id = ANY(@ids::uuid[]) AND qty > 0;

-- name: PatientsOfBatches :many
SELECT patient_id, batch_id, location_id, at, (-qty)::bigint AS qty, kind, ref_no FROM stock_movements
WHERE tenant_id = current_tenant_id() AND batch_id = ANY(@ids::uuid[]) AND patient_id IS NOT NULL
ORDER BY at DESC;

-- name: Values :many
-- Stock value per place at cost and MRP (1/100 paise), split into usable and expired.
SELECT b.location_id,
       COALESCE(sum(b.qty * x.cost_e4) FILTER (WHERE x.expiry IS NULL OR x.expiry >= @today::date), 0)::bigint AS cost_e4,
       COALESCE(sum(b.qty * x.mrp_e4) FILTER (WHERE x.expiry IS NULL OR x.expiry >= @today::date), 0)::bigint AS mrp_e4,
       COALESCE(sum(b.qty * x.cost_e4) FILTER (WHERE x.expiry < @today::date), 0)::bigint AS expired_e4,
       count(DISTINCT b.item_id)::int AS items
FROM stock_balances b JOIN stock_batches x ON x.tenant_id = b.tenant_id AND x.id = b.batch_id
WHERE b.tenant_id = current_tenant_id() AND b.qty > 0
GROUP BY b.location_id;

-- name: Suppliers :many
SELECT * FROM suppliers WHERE tenant_id = current_tenant_id() ORDER BY active DESC, lower(name);

-- name: Supplier :one
SELECT * FROM suppliers WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockSupplier :one
SELECT * FROM suppliers WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: SupplierByKey :one
SELECT * FROM suppliers WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddSupplier :one
INSERT INTO suppliers (tenant_id, name, gstin, drug_licence, phone, email, address, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: EditSupplier :one
UPDATE suppliers SET name = $3, gstin = $4, drug_licence = $5, phone = $6, email = $7, address = $8, active = $9, version = version + 1
WHERE tenant_id = current_tenant_id() AND id = $1 AND version = $2 RETURNING *;

-- name: Dues :many
SELECT s.id,
       COALESCE((SELECT sum(total_paise) FROM grns g WHERE g.tenant_id = s.tenant_id AND g.supplier_id = s.id), 0)::bigint AS billed,
       COALESCE((SELECT sum(value_paise) FROM supplier_returns r WHERE r.tenant_id = s.tenant_id AND r.supplier_id = s.id), 0)::bigint AS returned,
       COALESCE((SELECT sum(amount_paise) FROM supplier_payments p WHERE p.tenant_id = s.tenant_id AND p.supplier_id = s.id), 0)::bigint AS paid
FROM suppliers s WHERE s.tenant_id = current_tenant_id() AND (@id::uuid = '00000000-0000-0000-0000-000000000000' OR s.id = @id::uuid);

-- name: LastSuppliers :many
-- The supplier who last delivered each item, for the reorder list.
SELECT DISTINCT ON (x.item_id) x.item_id, x.supplier_id
FROM stock_batches x WHERE x.tenant_id = current_tenant_id() AND x.supplier_id IS NOT NULL
ORDER BY x.item_id, x.created_at DESC;

-- name: GRNByKey :one
SELECT * FROM grns WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddGRN :one
INSERT INTO grns (tenant_id, number, kind, location_id, supplier_id, po_id, invoice_no, invoice_date, taxable_paise, gst_paise, total_paise, received_by, received_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING *;

-- name: AddBatch :one
INSERT INTO stock_batches (tenant_id, item_id, grn_id, po_line_id, supplier_id, batch_no, expiry, qty, unit, per_base, rate_paise, mrp_paise,
                           gst_bp, taxable_paise, gst_paise, cost_e4, mrp_e4, position, created_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18) RETURNING *;

-- name: GRNs :many
SELECT * FROM grns WHERE tenant_id = current_tenant_id()
  AND (@supplier_id::uuid = '00000000-0000-0000-0000-000000000000' OR supplier_id = @supplier_id::uuid)
ORDER BY received_at DESC LIMIT @lim;

-- name: GRN :one
SELECT * FROM grns WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: BatchesOfGRN :many
SELECT x.*, i.name AS item_name FROM stock_batches x JOIN items i ON i.tenant_id = x.tenant_id AND i.id = x.item_id
WHERE x.tenant_id = current_tenant_id() AND x.grn_id = $1 ORDER BY x.position;

-- name: POByKey :one
SELECT * FROM purchase_orders WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddPO :one
INSERT INTO purchase_orders (tenant_id, number, supplier_id, location_id, status, note, total_paise, created_by, created_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: AddPOLine :exec
INSERT INTO po_lines (tenant_id, po_id, item_id, qty, unit, per_base, rate_paise, gst_bp, position)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8);

-- name: ClearPOLines :exec
DELETE FROM po_lines WHERE tenant_id = current_tenant_id() AND po_id = $1;

-- name: POs :many
SELECT * FROM purchase_orders WHERE tenant_id = current_tenant_id()
  AND (@status::text = '' OR status = @status::text)
  AND (@supplier_id::uuid = '00000000-0000-0000-0000-000000000000' OR supplier_id = @supplier_id::uuid)
ORDER BY created_at DESC LIMIT @lim;

-- name: PO :one
SELECT * FROM purchase_orders WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockPO :one
SELECT * FROM purchase_orders WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: POLines :many
SELECT l.*, i.name AS item_name, i.code AS item_code FROM po_lines l JOIN items i ON i.tenant_id = l.tenant_id AND i.id = l.item_id
WHERE l.tenant_id = current_tenant_id() AND l.po_id = $1 ORDER BY l.position;

-- name: EditPO :one
UPDATE purchase_orders SET supplier_id = $3, location_id = $4, note = $5, total_paise = $6, status = $7, version = version + 1
WHERE tenant_id = current_tenant_id() AND id = $1 AND version = $2 RETURNING *;

-- name: SetPOStatus :one
UPDATE purchase_orders SET status = $2, approved_by = $3, approved_at = $4, cancel_reason = $5, version = version + 1
WHERE tenant_id = current_tenant_id() AND id = $1 RETURNING *;

-- name: ReceivePOLine :one
UPDATE po_lines SET received = received + $2 WHERE tenant_id = current_tenant_id() AND id = $1 RETURNING *;

-- name: TransferByKey :one
SELECT * FROM stock_transfers WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddTransfer :one
INSERT INTO stock_transfers (tenant_id, number, from_id, to_id, status, note, sent_by, sent_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, 'sent', $4, $5, $6, $7) RETURNING *;

-- name: AddTransferLine :exec
INSERT INTO stock_transfer_lines (tenant_id, transfer_id, batch_id, item_id, sent) VALUES (current_tenant_id(), $1, $2, $3, $4);

-- name: Transfers :many
SELECT * FROM stock_transfers WHERE tenant_id = current_tenant_id()
  AND (from_id = @location_id OR to_id = @location_id)
ORDER BY (status = 'sent') DESC, sent_at DESC LIMIT @lim;

-- name: LockTransfer :one
SELECT * FROM stock_transfers WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: TransferLines :many
SELECT l.*, i.name AS item_name, x.batch_no, x.expiry, x.cost_e4 FROM stock_transfer_lines l
JOIN items i ON i.tenant_id = l.tenant_id AND i.id = l.item_id
JOIN stock_batches x ON x.tenant_id = l.tenant_id AND x.id = l.batch_id
WHERE l.tenant_id = current_tenant_id() AND l.transfer_id = ANY(@ids::uuid[]) ORDER BY i.name, x.batch_no;

-- name: ReceiveTransferLine :exec
UPDATE stock_transfer_lines SET received = $3 WHERE tenant_id = current_tenant_id() AND transfer_id = $1 AND batch_id = $2;

-- name: MarkReceived :one
UPDATE stock_transfers SET status = 'received', received_by = $2, received_at = $3
WHERE tenant_id = current_tenant_id() AND id = $1 AND status = 'sent' RETURNING *;

-- name: AdjustmentByKey :one
SELECT * FROM stock_adjustments WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddAdjustment :one
INSERT INTO stock_adjustments (tenant_id, number, location_id, kind, status, reason, note, value_e4, created_by, created_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, 'pending', $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: AddAdjustmentLine :exec
INSERT INTO stock_adjustment_lines (tenant_id, adjustment_id, batch_id, item_id, qty, system_qty) VALUES (current_tenant_id(), $1, $2, $3, $4, $5);

-- name: Adjustments :many
SELECT * FROM stock_adjustments WHERE tenant_id = current_tenant_id()
  AND (@location_id::uuid = '00000000-0000-0000-0000-000000000000' OR location_id = @location_id::uuid)
  AND (@status::text = '' OR status = @status::text)
ORDER BY (status = 'pending') DESC, created_at DESC LIMIT @lim;

-- name: LockAdjustment :one
SELECT * FROM stock_adjustments WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: AdjustmentLines :many
SELECT l.*, i.name AS item_name, x.batch_no, x.expiry, x.cost_e4 FROM stock_adjustment_lines l
JOIN items i ON i.tenant_id = l.tenant_id AND i.id = l.item_id
JOIN stock_batches x ON x.tenant_id = l.tenant_id AND x.id = l.batch_id
WHERE l.tenant_id = current_tenant_id() AND l.adjustment_id = ANY(@ids::uuid[]) ORDER BY i.name, x.batch_no;

-- name: DecideAdjustment :one
UPDATE stock_adjustments SET status = $2, decided_by = $3, decided_at = $4, reject_reason = $5
WHERE tenant_id = current_tenant_id() AND id = $1 AND status = 'pending' RETURNING *;

-- name: ReturnByKey :one
SELECT * FROM supplier_returns WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddReturn :one
INSERT INTO supplier_returns (tenant_id, number, supplier_id, location_id, batch_id, qty, value_paise, note, created_by, created_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING *;

-- name: Returns :many
SELECT r.*, i.name AS item_name, x.batch_no FROM supplier_returns r
JOIN stock_batches x ON x.tenant_id = r.tenant_id AND x.id = r.batch_id
JOIN items i ON i.tenant_id = x.tenant_id AND i.id = x.item_id
WHERE r.tenant_id = current_tenant_id() AND r.supplier_id = $1 ORDER BY r.created_at DESC LIMIT 200;

-- name: PaymentByKey :one
SELECT * FROM supplier_payments WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddPayment :one
INSERT INTO supplier_payments (tenant_id, number, supplier_id, amount_paise, mode, reference, paid_on, note, created_by, created_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING *;

-- name: Payments :many
SELECT * FROM supplier_payments WHERE tenant_id = current_tenant_id() AND supplier_id = $1 ORDER BY paid_on DESC, created_at DESC LIMIT 200;

-- name: InTransit :many
SELECT l.batch_id, l.sent, t.to_id, t.number FROM stock_transfer_lines l
JOIN stock_transfers t ON t.tenant_id = l.tenant_id AND t.id = l.transfer_id
WHERE l.tenant_id = current_tenant_id() AND l.batch_id = ANY(@ids::uuid[]) AND t.status = 'sent';

-- name: Balance :many
SELECT b.location_id, b.batch_id, b.item_id, b.qty, x.batch_no, x.expiry, x.cost_e4, x.mrp_e4, x.supplier_id, x.created_at
FROM stock_balances b JOIN stock_batches x ON x.tenant_id = b.tenant_id AND x.id = b.batch_id
WHERE b.tenant_id = current_tenant_id() AND b.location_id = $1 AND b.batch_id = $2;

-- name: TakeFromBalance :many
-- Postgres checks an INSERT's proposed row before ON CONFLICT, so takes update the row directly.
UPDATE stock_balances SET qty = qty + @qty WHERE tenant_id = current_tenant_id() AND location_id = @location_id AND batch_id = @batch_id
RETURNING qty;

-- name: BalancesOfItems :many
-- Batches with stock of some items at one place, earliest expiry first (pharmacy counter).
SELECT b.batch_id, b.item_id, b.qty, x.batch_no, x.expiry, x.mrp_e4
FROM stock_balances b
JOIN stock_batches x ON x.tenant_id = b.tenant_id AND x.id = b.batch_id
WHERE b.tenant_id = current_tenant_id() AND b.location_id = @location_id AND b.qty > 0 AND b.item_id = ANY(@ids::uuid[])
ORDER BY b.item_id, x.expiry NULLS LAST, x.created_at, x.id;

-- name: ItemByBarcode :one
SELECT * FROM items WHERE tenant_id = current_tenant_id() AND barcode = $1 AND active;

-- name: MoveStock :execrows
UPDATE stock_movements SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;

-- name: TransfersByID :many
SELECT * FROM stock_transfers WHERE tenant_id = current_tenant_id() AND id = ANY(@ids::uuid[]) ORDER BY sent_at;

-- name: LowByBranch :many
-- How many items at each branch are at or below a place's reorder level.
SELECT l.branch_id, count(*) AS items
FROM location_items li
JOIN stock_locations l ON l.tenant_id = li.tenant_id AND l.id = li.location_id AND l.active
JOIN items i ON i.tenant_id = li.tenant_id AND i.id = li.item_id AND i.active
WHERE li.tenant_id = current_tenant_id() AND li.reorder_level > 0
  AND li.reorder_level >= (SELECT COALESCE(sum(b.qty), 0) FROM stock_balances b WHERE b.tenant_id = li.tenant_id AND b.location_id = li.location_id AND b.item_id = li.item_id)
GROUP BY l.branch_id;
