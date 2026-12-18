-- name: Pharmacies :many
SELECT * FROM pharmacies WHERE tenant_id = current_tenant_id() ORDER BY lower(name);

-- name: Pharmacy :one
SELECT * FROM pharmacies WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: PharmacyOfUser :one
SELECT * FROM pharmacies WHERE tenant_id = current_tenant_id() AND counter_user = $1;

-- name: LockPharmacy :one
SELECT * FROM pharmacies WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: PharmacyByKey :one
SELECT * FROM pharmacies WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddPharmacy :one
INSERT INTO pharmacies (tenant_id, branch_id, location_id, name, counter_user, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6) RETURNING *;

-- name: EditPharmacy :one
UPDATE pharmacies SET name = $2, counter_user = $3, version = version + 1
WHERE tenant_id = current_tenant_id() AND id = $1 RETURNING *;

-- name: SetPharmacyStatus :one
UPDATE pharmacies SET status = $2, pause_reason = $3, version = version + 1
WHERE tenant_id = current_tenant_id() AND id = $1 RETURNING *;

-- name: NextNo :one
INSERT INTO pharmacy_sequences (tenant_id, kind, last) VALUES (current_tenant_id(), $1, 1)
ON CONFLICT (tenant_id, kind) DO UPDATE SET last = pharmacy_sequences.last + 1
RETURNING last;

-- name: SaleByKey :one
SELECT * FROM pharmacy_sales WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: SaleOfRx :one
SELECT * FROM pharmacy_sales WHERE tenant_id = current_tenant_id() AND prescription_id = $1;

-- name: AddSale :one
INSERT INTO pharmacy_sales (tenant_id, number, pharmacy_id, branch_id, kind, settle, prescription_id, patient_id, customer, phone,
    prescriber, prescriber_reg, gross_paise, discount_paise, taxable_paise, tax_paise, round_paise, total_paise, client_key, sold_by, sold_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20) RETURNING *;

-- name: AddSaleLine :exec
INSERT INTO pharmacy_sale_lines (tenant_id, sale_id, position, item_id, batch_id, name, hsn, schedule, qty, mrp_e4, discount_bp, gst_bp,
    amount_paise, taxable_paise, tax_paise)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: Sale :one
SELECT * FROM pharmacy_sales WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockSale :one
SELECT * FROM pharmacy_sales WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: Sales :many
SELECT * FROM pharmacy_sales
WHERE tenant_id = current_tenant_id() AND pharmacy_id = $1 AND sold_at >= @from_at::timestamptz AND sold_at < @to_at::timestamptz
  AND (@q::text = '' OR number ILIKE '%' || @q::text || '%' OR customer ILIKE '%' || @q::text || '%')
ORDER BY sold_at DESC LIMIT 500;

-- name: SaleLines :many
SELECT * FROM pharmacy_sale_lines WHERE tenant_id = current_tenant_id() AND sale_id = ANY(@ids::uuid[]) ORDER BY sale_id, position;

-- name: AddPayment :exec
INSERT INTO pharmacy_payments (tenant_id, sale_id, return_id, kind, method, amount_paise, reference, by_user, at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8);

-- name: PaymentsOf :many
SELECT * FROM pharmacy_payments WHERE tenant_id = current_tenant_id() AND sale_id = ANY(@ids::uuid[]) ORDER BY at, id;

-- name: ReturnByKey :one
SELECT * FROM sale_returns WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddReturn :one
INSERT INTO sale_returns (tenant_id, number, sale_id, reason, total_paise, client_key, by_user, at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: AddReturnLine :exec
INSERT INTO sale_return_lines (tenant_id, return_id, sale_id, position, qty, amount_paise)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5);

-- name: ReturnsOf :many
SELECT * FROM sale_returns WHERE tenant_id = current_tenant_id() AND sale_id = ANY(@ids::uuid[]) ORDER BY at;

-- name: ReturnedOf :many
SELECT position, COALESCE(sum(qty), 0)::bigint AS qty, COALESCE(sum(amount_paise), 0)::bigint AS amount_paise
FROM sale_return_lines WHERE tenant_id = current_tenant_id() AND sale_id = $1 GROUP BY position;

-- name: Held :many
SELECT * FROM held_bills WHERE tenant_id = current_tenant_id() AND pharmacy_id = $1 ORDER BY at DESC;

-- name: HeldByKey :one
SELECT * FROM held_bills WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddHeld :one
INSERT INTO held_bills (tenant_id, pharmacy_id, label, lines, client_key, by_user, at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6) RETURNING *;

-- name: CountHeld :one
SELECT count(*) FROM held_bills WHERE tenant_id = current_tenant_id() AND pharmacy_id = $1;

-- name: DropHeld :execrows
DELETE FROM held_bills WHERE tenant_id = current_tenant_id() AND pharmacy_id = $1 AND id = $2;

-- name: AddH1 :exec
INSERT INTO h1_register (tenant_id, pharmacy_id, sale_id, position, at, patient, phone, prescriber, prescriber_reg, item, schedule, batch_no, qty)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: H1 :many
SELECT h.*, s.number AS sale_no FROM h1_register h
JOIN pharmacy_sales s ON s.tenant_id = h.tenant_id AND s.id = h.sale_id
WHERE h.tenant_id = current_tenant_id() AND h.pharmacy_id = $1 AND h.at >= @from_at::timestamptz AND h.at < @to_at::timestamptz
ORDER BY h.at DESC;

-- name: SendRx :one
INSERT INTO rx_sends (tenant_id, prescription_id, pharmacy_id, sent_by, sent_at)
VALUES (current_tenant_id(), $1, $2, $3, $4)
ON CONFLICT (tenant_id, prescription_id) DO NOTHING RETURNING *;

-- name: SendsOf :many
SELECT * FROM rx_sends WHERE tenant_id = current_tenant_id() AND prescription_id = ANY(@ids::uuid[]);

-- name: Compare :many
-- Sales per pharmacy between two times: counter money in and out, and sales to patients' charges.
SELECT s.pharmacy_id, count(*)::bigint AS sales,
       COALESCE(sum(s.total_paise) FILTER (WHERE s.settle = 'counter'), 0)::bigint AS counter_paise,
       COALESCE(sum(s.total_paise) FILTER (WHERE s.settle = 'charges'), 0)::bigint AS charged_paise
FROM pharmacy_sales s
WHERE s.tenant_id = current_tenant_id() AND s.sold_at >= @from_at::timestamptz AND s.sold_at < @to_at::timestamptz
GROUP BY s.pharmacy_id;

-- name: Refunded :many
SELECT s.pharmacy_id, COALESCE(sum(r.total_paise), 0)::bigint AS refunded_paise
FROM sale_returns r JOIN pharmacy_sales s ON s.tenant_id = r.tenant_id AND s.id = r.sale_id
WHERE r.tenant_id = current_tenant_id() AND r.at >= @from_at::timestamptz AND r.at < @to_at::timestamptz
GROUP BY s.pharmacy_id;

-- name: DayMoney :many
SELECT p.kind, p.method, COALESCE(sum(p.amount_paise), 0)::bigint AS amount_paise
FROM pharmacy_payments p JOIN pharmacy_sales s ON s.tenant_id = p.tenant_id AND s.id = p.sale_id
WHERE p.tenant_id = current_tenant_id() AND s.pharmacy_id = $1 AND p.at >= @from_at::timestamptz AND p.at < @to_at::timestamptz
GROUP BY p.kind, p.method;

-- name: MoveSales :execrows
UPDATE pharmacy_sales SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;

-- name: Facts :many
-- Counter sales, returns and money per branch and day. Sales put on a patient's bill are counted with the bill.
SELECT s.branch_id, (s.sold_at AT TIME ZONE 'Asia/Kolkata')::date AS day, 'sold'::text AS kind, ''::text AS key, sum(s.total_paise)::bigint AS paise, count(*)::bigint AS count
FROM pharmacy_sales s
WHERE s.tenant_id = current_tenant_id() AND s.settle = 'counter' AND (sqlc.narg(branch)::uuid IS NULL OR s.branch_id = sqlc.narg(branch)) AND s.sold_at >= @from_at::timestamptz AND s.sold_at < @to_at::timestamptz
GROUP BY 1, 2
UNION ALL
SELECT s.branch_id, (r.at AT TIME ZONE 'Asia/Kolkata')::date, 'returned', '', sum(r.total_paise)::bigint, count(*)::bigint
FROM sale_returns r JOIN pharmacy_sales s ON s.tenant_id = r.tenant_id AND s.id = r.sale_id
WHERE r.tenant_id = current_tenant_id() AND s.settle = 'counter' AND (sqlc.narg(branch)::uuid IS NULL OR s.branch_id = sqlc.narg(branch)) AND r.at >= @from_at::timestamptz AND r.at < @to_at::timestamptz
GROUP BY 1, 2
UNION ALL
SELECT s.branch_id, (p.at AT TIME ZONE 'Asia/Kolkata')::date, 'taken', p.method, sum(CASE WHEN p.kind = 'payment' THEN p.amount_paise ELSE -p.amount_paise END)::bigint, count(*)::bigint
FROM pharmacy_payments p JOIN pharmacy_sales s ON s.tenant_id = p.tenant_id AND s.id = p.sale_id
WHERE p.tenant_id = current_tenant_id() AND (sqlc.narg(branch)::uuid IS NULL OR s.branch_id = sqlc.narg(branch)) AND p.at >= @from_at::timestamptz AND p.at < @to_at::timestamptz
GROUP BY 1, 2, 4;
