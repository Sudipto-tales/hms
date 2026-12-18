-- name: AddCharge :one
INSERT INTO charges (tenant_id, branch_id, patient_id, source, source_ref, visit_id, department_id, doctor_id, tariff_id, description, code, qty, rate_paise, exempt, tax_bp, visit_at, added_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
ON CONFLICT (tenant_id, source, source_ref) DO NOTHING
RETURNING *;

-- name: ChargeBySource :one
SELECT * FROM charges WHERE tenant_id = current_tenant_id() AND source = $1 AND source_ref = $2;

-- name: ChargesOf :many
SELECT * FROM charges WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY created_at, id;

-- name: LockCharges :many
SELECT * FROM charges WHERE tenant_id = current_tenant_id() AND id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY id FOR UPDATE;

-- name: LockCharge :one
SELECT * FROM charges WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: MarkBilled :exec
UPDATE charges SET status = 'billed' WHERE tenant_id = current_tenant_id() AND id = ANY(sqlc.arg(ids)::uuid[]) AND status = 'unbilled';

-- name: CancelCharge :exec
UPDATE charges SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = now()
WHERE tenant_id = current_tenant_id() AND id = $1 AND status = 'unbilled';

-- name: UnbilledAt :one
SELECT count(DISTINCT patient_id)::bigint AS patients, coalesce(sum(qty * rate_paise), 0)::bigint AS paise
FROM charges WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND status = 'unbilled';

-- name: NextSeq :one
INSERT INTO bill_sequences (tenant_id, branch_id, fy, last) VALUES (current_tenant_id(), $1, $2, 1)
ON CONFLICT (tenant_id, branch_id, fy) DO UPDATE SET last = bill_sequences.last + 1
RETURNING last;

-- name: AddBill :one
INSERT INTO bills (tenant_id, branch_id, patient_id, number, fy, seq, title, subtotal_paise, discount_paise, tax_paise, igst, round_paise, total_paise,
    discount_note, header, choices, template, diagnosis, client_key, issued_by, created_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
RETURNING *;

-- name: AddLine :exec
INSERT INTO bill_lines (tenant_id, bill_id, position, charge_id, description, code, qty, rate_paise, discount_paise, exempt, tax_bp, tax_paise, amount_paise, day, department, doctor)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15);

-- name: BillByKey :one
SELECT * FROM bills WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: Bill :one
SELECT * FROM bills WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Lines :many
SELECT * FROM bill_lines WHERE tenant_id = current_tenant_id() AND bill_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY bill_id, position;

-- name: BillsAt :many
SELECT * FROM bills WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND created_at >= sqlc.arg(since)
ORDER BY created_at DESC LIMIT 500;

-- name: BillsOf :many
SELECT * FROM bills WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY created_at DESC;

-- name: BillOfCharges :many
SELECT l.charge_id, b.id, b.number FROM bill_lines l JOIN bills b ON b.tenant_id = l.tenant_id AND b.id = l.bill_id
WHERE l.tenant_id = current_tenant_id() AND l.charge_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: Presets :many
SELECT * FROM print_presets WHERE tenant_id = current_tenant_id() ORDER BY is_default DESC, name;

-- name: AddPreset :one
INSERT INTO print_presets (tenant_id, name, choices, template, created_by) VALUES (current_tenant_id(), $1, $2, $3, $4)
ON CONFLICT (tenant_id, name) DO UPDATE SET choices = excluded.choices, template = excluded.template
RETURNING *;

-- name: DropPreset :execrows
DELETE FROM print_presets WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: ClearDefault :exec
UPDATE print_presets SET is_default = false WHERE tenant_id = current_tenant_id() AND is_default;

-- name: SetDefault :execrows
UPDATE print_presets SET is_default = true WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LastConsultation :one
SELECT visit_at FROM charges
WHERE tenant_id = current_tenant_id() AND source = 'consultation' AND patient_id = $1 AND doctor_id = $2 AND status <> 'cancelled'
  AND source_ref <> sqlc.arg(before)::uuid AND visit_at < sqlc.arg(upto)
ORDER BY visit_at DESC LIMIT 1;

-- name: LockBill :exec
SELECT pg_advisory_xact_lock(hashtext('bill:' || sqlc.arg(id)::uuid::text));

-- name: NextDoc :one
INSERT INTO doc_sequences (tenant_id, branch_id, kind, fy, last) VALUES (current_tenant_id(), $1, $2, $3, 1)
ON CONFLICT (tenant_id, branch_id, kind, fy) DO UPDATE SET last = doc_sequences.last + 1
RETURNING last;

-- name: AddPayment :one
INSERT INTO payments (tenant_id, branch_id, bill_id, patient_id, kind, method, amount_paise, reference, reason, number, day, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: PaymentByKey :one
SELECT * FROM payments WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: PaymentsOf :many
SELECT * FROM payments WHERE tenant_id = current_tenant_id() AND bill_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY created_at, id;

-- name: CreditOf :many
SELECT * FROM credit_notes WHERE tenant_id = current_tenant_id() AND bill_id = ANY(sqlc.arg(ids)::uuid[]);

-- name: CreditByKey :one
SELECT * FROM credit_notes WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddCredit :one
INSERT INTO credit_notes (tenant_id, branch_id, bill_id, number, reason, day, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ChargesOfBill :many
SELECT c.* FROM charges c JOIN bill_lines l ON l.tenant_id = c.tenant_id AND l.charge_id = c.id
WHERE l.tenant_id = current_tenant_id() AND l.bill_id = $1 ORDER BY l.position;

-- name: Closure :one
SELECT * FROM day_closures WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND day = $2;

-- name: AddClosure :one
INSERT INTO day_closures (tenant_id, branch_id, day, totals, cash_counted_paise, note, closed_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: PaymentsOn :many
SELECT * FROM payments WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND day = $2 ORDER BY created_at, id;

-- name: BillsBetween :many
SELECT * FROM bills WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND created_at >= sqlc.arg(since) AND created_at < sqlc.arg(until)
ORDER BY created_at;

-- name: CreditsOn :many
SELECT * FROM credit_notes WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND day = $2;

-- name: LockDay :exec
SELECT pg_advisory_xact_lock(hashtext('day:' || sqlc.arg(branch)::uuid::text || ':' || sqlc.arg(day)::text));

-- name: Gateways :many
SELECT * FROM payment_gateways WHERE tenant_id = current_tenant_id() ORDER BY provider;

-- name: GatewayOf :one
SELECT * FROM payment_gateways WHERE tenant_id = current_tenant_id() AND provider = $1;

-- name: GatewayByID :one
SELECT * FROM payment_gateways WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: DefaultGateway :one
SELECT * FROM payment_gateways WHERE tenant_id = current_tenant_id() AND is_default AND enabled;

-- name: CountDefault :one
SELECT count(*) FROM payment_gateways WHERE tenant_id = current_tenant_id() AND is_default AND enabled;

-- name: SaveGateway :one
INSERT INTO payment_gateways (id, tenant_id, provider, mode, key_hint, secrets, secrets_key, enabled, is_default, updated_by, updated_at)
VALUES ($1, current_tenant_id(), $2, $3, $4, $5, $6, true, $7, $8, $9)
ON CONFLICT (tenant_id, provider) DO UPDATE SET mode = EXCLUDED.mode, key_hint = EXCLUDED.key_hint, secrets = EXCLUDED.secrets,
    secrets_key = EXCLUDED.secrets_key, enabled = true, is_default = EXCLUDED.is_default, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: ClearDefaultGateway :exec
UPDATE payment_gateways SET is_default = false WHERE tenant_id = current_tenant_id() AND is_default;

-- name: SetGateway :exec
UPDATE payment_gateways SET enabled = $2, is_default = $3 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: GatewaySeen :exec
UPDATE payment_gateways SET last_event = $2, last_event_at = $3 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: AddLink :one
INSERT INTO payment_links (id, tenant_id, branch_id, bill_id, gateway_id, kind, amount_paise, purpose, phone, ref, url, expires_at, client_key, created_by, created_at)
VALUES ($1, current_tenant_id(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
ON CONFLICT (tenant_id, client_key) DO NOTHING
RETURNING *;

-- name: AddPortalLink :one
INSERT INTO payment_links (id, tenant_id, branch_id, bill_id, gateway_id, kind, amount_paise, purpose, phone, ref, url, expires_at, client_key, portal_account, created_at)
VALUES ($1, current_tenant_id(), $2, $3, $4, 'link', $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (tenant_id, client_key) DO NOTHING
RETURNING *;

-- name: PortalLinks :many
SELECT * FROM payment_links WHERE tenant_id = current_tenant_id() AND bill_id = $1 AND portal_account IS NOT NULL ORDER BY created_at DESC;

-- name: LinkByKey :one
SELECT * FROM payment_links WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: Link :one
SELECT * FROM payment_links WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LinkByRef :one
SELECT * FROM payment_links WHERE tenant_id = current_tenant_id() AND gateway_id = $1 AND ref = $2;

-- name: LinksOfBill :many
SELECT * FROM payment_links WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND bill_id = $2 ORDER BY created_at DESC;

-- name: LinksAt :many
SELECT * FROM payment_links WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND created_at >= sqlc.arg(since) ORDER BY created_at DESC LIMIT 500;

-- name: CancelLink :execrows
UPDATE payment_links SET status = 'cancelled', cancelled_by = $2 WHERE tenant_id = current_tenant_id() AND id = $1 AND status = 'pending';

-- name: LinkPaid :execrows
UPDATE payment_links SET status = 'paid', paid_at = $2 WHERE tenant_id = current_tenant_id() AND id = $1 AND status = 'pending';

-- name: PaymentByRef :one
SELECT * FROM payments WHERE tenant_id = current_tenant_id() AND gateway_id = $1 AND gateway_ref = $2;

-- name: AddOnline :one
INSERT INTO payments (tenant_id, branch_id, bill_id, patient_id, kind, method, amount_paise, reference, reason, number, day, client_key,
    gateway_id, gateway_ref, link_id, fee_paise, fee_tax_paise, created_at)
VALUES (current_tenant_id(), $1, $2, $3, 'payment', $4, $5, $6, '', $7, $8, $9, $10, $11, $12, $13, $14, $15)
RETURNING *;

-- name: OnlineBetween :many
SELECT p.id, p.created_at, p.number, p.method, p.reference, p.amount_paise, p.fee_paise, p.fee_tax_paise, b.number AS bill_number, b.header, g.provider
FROM payments p
JOIN bills b ON b.tenant_id = p.tenant_id AND b.id = p.bill_id
JOIN payment_gateways g ON g.tenant_id = p.tenant_id AND g.id = p.gateway_id
WHERE p.tenant_id = current_tenant_id() AND p.branch_id = $1 AND p.kind = 'payment' AND p.gateway_id IS NOT NULL
  AND p.day BETWEEN sqlc.arg(from_day) AND sqlc.arg(to_day)
ORDER BY p.created_at DESC;

-- name: MoveCharges :execrows
UPDATE charges SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;

-- name: MoveBills :execrows
UPDATE bills SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;

-- name: MovePayments :execrows
UPDATE payments SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;

-- name: BilledByDay :many
-- What was billed each day, without bills a credit note has cancelled.
SELECT (b.created_at AT TIME ZONE 'Asia/Kolkata')::date AS day, sum(b.total_paise)::bigint AS paise
FROM bills b
WHERE b.tenant_id = current_tenant_id() AND b.branch_id = $1 AND b.created_at >= sqlc.arg(since)
  AND NOT EXISTS (SELECT 1 FROM credit_notes c WHERE c.tenant_id = b.tenant_id AND c.bill_id = b.id)
GROUP BY 1;

-- name: TakenByDay :many
SELECT day, kind, method, sum(amount_paise)::bigint AS paise FROM payments
WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND day >= sqlc.arg(since)::date
GROUP BY day, kind, method;

-- name: Owed :many
-- Bills still owed, the largest first; every row carries the totals of all of them. As in moneyOf: refunded money is owed
-- again until a credit note cancels the bill.
SELECT b.id, b.number, (b.header -> 'patient' ->> 'name')::text AS patient, b.patient_id, b.created_at, (b.total_paise - coalesce(p.net, 0))::bigint AS due_paise,
       (coalesce(p.net, 0) > 0)::boolean AS part, count(*) OVER () AS bills, (sum(b.total_paise - coalesce(p.net, 0)) OVER ())::bigint AS all_paise
FROM bills b
LEFT JOIN (
    SELECT bill_id, sum(CASE WHEN kind = 'payment' THEN amount_paise ELSE -amount_paise END) AS net
    FROM payments WHERE tenant_id = current_tenant_id() GROUP BY bill_id
) p ON p.bill_id = b.id
WHERE b.tenant_id = current_tenant_id() AND b.branch_id = $1
  AND b.total_paise > coalesce(p.net, 0)
  AND NOT EXISTS (SELECT 1 FROM credit_notes c WHERE c.tenant_id = b.tenant_id AND c.bill_id = b.id)
ORDER BY due_paise DESC, b.created_at
LIMIT sqlc.arg(lim);

-- name: FactMoney :many
-- Bills issued, bills credited and money taken, per branch and day. NULL branch: every branch.
SELECT b.branch_id, (b.created_at AT TIME ZONE 'Asia/Kolkata')::date AS day, 'billed'::text AS kind, ''::text AS key, sum(b.total_paise)::bigint AS paise, count(*)::bigint AS count
FROM bills b
WHERE b.tenant_id = current_tenant_id() AND (sqlc.narg(branch)::uuid IS NULL OR b.branch_id = sqlc.narg(branch)) AND b.created_at >= sqlc.arg(from_at)::timestamptz AND b.created_at < sqlc.arg(to_at)::timestamptz
GROUP BY 1, 2
UNION ALL
SELECT c.branch_id, c.day, 'credited', '', sum(b.total_paise)::bigint, count(*)::bigint
FROM credit_notes c JOIN bills b ON b.tenant_id = c.tenant_id AND b.id = c.bill_id
WHERE c.tenant_id = current_tenant_id() AND (sqlc.narg(branch)::uuid IS NULL OR c.branch_id = sqlc.narg(branch)) AND c.day >= sqlc.arg(from_day)::date AND c.day <= sqlc.arg(to_day)::date
GROUP BY 1, 2
UNION ALL
SELECT p.branch_id, p.day, 'taken', p.method, sum(CASE WHEN p.kind = 'payment' THEN p.amount_paise ELSE -p.amount_paise END)::bigint, count(*)::bigint
FROM payments p
WHERE p.tenant_id = current_tenant_id() AND (sqlc.narg(branch)::uuid IS NULL OR p.branch_id = sqlc.narg(branch)) AND p.day >= sqlc.arg(from_day)::date AND p.day <= sqlc.arg(to_day)::date
GROUP BY 1, 2, 4;

-- name: FactLines :many
-- Every bill line with tax, on the day it was billed, and taken off again on the day its bill was credited.
WITH moved AS (
    SELECT b.id, b.branch_id, (b.created_at AT TIME ZONE 'Asia/Kolkata')::date AS day, 1 AS sign FROM bills b
    WHERE b.tenant_id = current_tenant_id() AND (sqlc.narg(branch)::uuid IS NULL OR b.branch_id = sqlc.narg(branch)) AND b.created_at >= sqlc.arg(from_at)::timestamptz AND b.created_at < sqlc.arg(to_at)::timestamptz
    UNION ALL
    SELECT c.bill_id, c.branch_id, c.day, -1 FROM credit_notes c
    WHERE c.tenant_id = current_tenant_id() AND (sqlc.narg(branch)::uuid IS NULL OR c.branch_id = sqlc.narg(branch)) AND c.day >= sqlc.arg(from_day)::date AND c.day <= sqlc.arg(to_day)::date
), lines AS (
    SELECT m.branch_id, m.day, m.sign, l.qty, (l.amount_paise + l.tax_paise) * m.sign AS paise, l.department, l.description, c.doctor_id,
           CASE WHEN c.source = 'rebill' THEN coalesce(o.source, 'rebill') ELSE c.source END AS source
    FROM moved m
    JOIN bill_lines l ON l.tenant_id = current_tenant_id() AND l.bill_id = m.id
    JOIN charges c ON c.tenant_id = l.tenant_id AND c.id = l.charge_id
    LEFT JOIN charges o ON c.source = 'rebill' AND o.tenant_id = c.tenant_id AND o.id = c.source_ref
)
SELECT branch_id, day, (CASE WHEN GROUPING(department) = 0 THEN 'department' WHEN GROUPING(description) = 0 THEN 'service' ELSE 'doctor_paid' END)::text AS kind,
       (CASE WHEN GROUPING(department) = 0 THEN department WHEN GROUPING(description) = 0 THEN description ELSE coalesce(doctor_id::text, '') END)::text AS key,
       (CASE WHEN GROUPING(source) = 0 THEN source ELSE '' END)::text AS source, sum(paise)::bigint AS paise, sum(qty * sign)::bigint AS count
FROM lines
GROUP BY GROUPING SETS ((branch_id, day, department, source), (branch_id, day, description, source), (branch_id, day, doctor_id));

-- name: AllOwed :one
SELECT count(*) AS bills, coalesce(sum(b.total_paise - coalesce(p.net, 0)), 0)::bigint AS paise
FROM bills b
LEFT JOIN (
    SELECT bill_id, sum(CASE WHEN kind = 'payment' THEN amount_paise ELSE -amount_paise END) AS net
    FROM payments WHERE tenant_id = current_tenant_id() GROUP BY bill_id
) p ON p.bill_id = b.id
WHERE b.tenant_id = current_tenant_id() AND b.branch_id = $1 AND b.total_paise > coalesce(p.net, 0)
  AND NOT EXISTS (SELECT 1 FROM credit_notes c WHERE c.tenant_id = b.tenant_id AND c.bill_id = b.id);
