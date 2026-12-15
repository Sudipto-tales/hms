-- name: NextNumber :one
INSERT INTO rad_sequences (tenant_id, last) VALUES (current_tenant_id(), 1)
ON CONFLICT (tenant_id) DO UPDATE SET last = rad_sequences.last + 1
RETURNING last;

-- name: OrderByKey :one
SELECT * FROM rad_orders WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddOrder :one
INSERT INTO rad_orders (tenant_id, number, branch_id, patient_id, encounter_id, visit_id, doctor_id, outside_doctor, modality, study, tariff_id,
    contrast, priority, slot_at, room, note, client_key, created_by, created_at, updated_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18)
RETURNING *;

-- name: Order :one
SELECT * FROM rad_orders WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockOrder :one
SELECT * FROM rad_orders WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: Worklist :many
SELECT * FROM rad_orders
WHERE tenant_id = current_tenant_id() AND branch_id = $1
  AND (status NOT IN ('reported', 'cancelled') OR updated_at >= sqlc.arg(since))
ORDER BY slot_at
LIMIT 500;

-- name: OrdersOfPatient :many
SELECT * FROM rad_orders WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY created_at DESC LIMIT 200;

-- name: OrdersOfEncounter :many
SELECT * FROM rad_orders WHERE tenant_id = current_tenant_id() AND encounter_id = $1 ORDER BY created_at DESC;

-- name: Move :one
UPDATE rad_orders SET status = $2, updated_at = $3
WHERE tenant_id = current_tenant_id() AND id = $1
RETURNING *;

-- name: Cancel :one
UPDATE rad_orders SET status = 'cancelled', cancel_reason = $2, updated_at = $3
WHERE tenant_id = current_tenant_id() AND id = $1 AND status = 'scheduled'
RETURNING *;

-- name: AddImage :one
INSERT INTO rad_images (tenant_id, order_id, file_key, mime, size_bytes, uploaded_by, uploaded_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: Images :many
SELECT * FROM rad_images WHERE tenant_id = current_tenant_id() AND order_id = $1 ORDER BY uploaded_at;

-- name: CountImages :one
SELECT count(*) FROM rad_images WHERE tenant_id = current_tenant_id() AND order_id = $1;

-- name: Image :one
SELECT * FROM rad_images WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Reports :many
SELECT * FROM rad_reports WHERE tenant_id = current_tenant_id() AND order_id = $1 ORDER BY version DESC;

-- name: LatestReports :many
SELECT DISTINCT ON (order_id) * FROM rad_reports
WHERE tenant_id = current_tenant_id() AND order_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY order_id, version DESC;

-- name: AddReport :one
INSERT INTO rad_reports (tenant_id, order_id, version, findings, impression, critical, reason, signed_by, signed_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: Report :one
SELECT * FROM rad_reports WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Criticals :many
SELECT r.* FROM rad_reports r
JOIN rad_orders o ON o.tenant_id = r.tenant_id AND o.id = r.order_id
WHERE r.tenant_id = current_tenant_id() AND r.critical AND o.branch_id = $1 AND r.signed_at >= sqlc.arg(since)
  AND r.version = (SELECT max(version) FROM rad_reports x WHERE x.tenant_id = r.tenant_id AND x.order_id = r.order_id)
  AND NOT EXISTS (SELECT 1 FROM rad_critical_acks a WHERE a.tenant_id = r.tenant_id AND a.report_id = r.id)
ORDER BY r.signed_at DESC
LIMIT 100;

-- name: Ack :execrows
INSERT INTO rad_critical_acks (tenant_id, report_id, ack_by, ack_at) VALUES (current_tenant_id(), $1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: OrdersByID :many
SELECT * FROM rad_orders WHERE tenant_id = current_tenant_id() AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: MoveRadOrders :execrows
UPDATE rad_orders SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;
