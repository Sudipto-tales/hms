-- name: Tests :many
SELECT * FROM lab_tests WHERE tenant_id = current_tenant_id() ORDER BY section, name;

-- name: Test :one
SELECT * FROM lab_tests WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: TestByCode :one
SELECT * FROM lab_tests WHERE tenant_id = current_tenant_id() AND code = $1;

-- name: TestsByID :many
SELECT * FROM lab_tests WHERE tenant_id = current_tenant_id() AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: AddTest :one
INSERT INTO lab_tests (tenant_id, code, name, section, sample, tariff_id, tat_hours, parameters, active, updated_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (tenant_id, code) DO NOTHING
RETURNING *;

-- name: SaveTest :one
UPDATE lab_tests SET code = $2, name = $3, section = $4, sample = $5, tariff_id = $6, tat_hours = $7, parameters = $8, active = $9,
    updated_by = $10, updated_at = now()
WHERE tenant_id = current_tenant_id() AND id = $1
RETURNING *;

-- name: NextNumber :one
INSERT INTO lab_sequences (tenant_id, kind, last) VALUES (current_tenant_id(), $1, 1)
ON CONFLICT (tenant_id, kind) DO UPDATE SET last = lab_sequences.last + 1
RETURNING last;

-- name: OrderByKey :one
SELECT * FROM lab_orders WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddOrder :one
INSERT INTO lab_orders (tenant_id, number, branch_id, patient_id, encounter_id, visit_id, doctor_id, outside_doctor, priority, note, client_key, created_by, created_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: AddItem :one
INSERT INTO lab_order_items (tenant_id, order_id, branch_id, position, test_id, code, name, section, sample, updated_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: OrdersByID :many
SELECT * FROM lab_orders WHERE tenant_id = current_tenant_id() AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: Worklist :many
SELECT * FROM lab_order_items
WHERE tenant_id = current_tenant_id() AND branch_id = $1
  AND (status NOT IN ('released', 'cancelled') OR updated_at >= sqlc.arg(since))
ORDER BY updated_at DESC
LIMIT 500;

-- name: ItemsOfOrders :many
SELECT * FROM lab_order_items WHERE tenant_id = current_tenant_id() AND order_id = ANY(sqlc.arg(ids)::uuid[]) ORDER BY order_id, position;

-- name: OrdersOfPatient :many
SELECT * FROM lab_orders WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY created_at DESC LIMIT 200;

-- name: OrdersOfEncounter :many
SELECT * FROM lab_orders WHERE tenant_id = current_tenant_id() AND encounter_id = $1 ORDER BY created_at DESC;

-- name: LockItem :one
SELECT * FROM lab_order_items WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: Order :one
SELECT * FROM lab_orders WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: SampleOf :one
SELECT * FROM lab_samples WHERE tenant_id = current_tenant_id() AND order_id = $1 AND sample = $2;

-- name: AddSample :one
INSERT INTO lab_samples (tenant_id, number, order_id, sample, collected_by, collected_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5)
RETURNING *;

-- name: SamplesByID :many
SELECT * FROM lab_samples WHERE tenant_id = current_tenant_id() AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: Collect :many
UPDATE lab_order_items SET status = 'collected', sample_id = sqlc.arg(sample_id), updated_at = sqlc.arg(at)
WHERE tenant_id = current_tenant_id() AND order_id = sqlc.arg(order_id) AND sample = sqlc.arg(sample) AND status = 'ordered'
RETURNING *;

-- name: Start :one
UPDATE lab_order_items SET status = 'processing', started_by = $2, started_at = $3, updated_at = $3
WHERE tenant_id = current_tenant_id() AND id = $1 AND status = 'collected'
RETURNING *;

-- name: Cancel :one
UPDATE lab_order_items SET status = 'cancelled', cancel_reason = $2, cancelled_by = $3, cancelled_at = $4, updated_at = $4
WHERE tenant_id = current_tenant_id() AND id = $1 AND status = 'ordered'
RETURNING *;

-- name: Item :one
SELECT * FROM lab_order_items WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockOrder :one
SELECT id FROM lab_orders WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: ResultsOf :many
SELECT * FROM lab_results WHERE tenant_id = current_tenant_id() AND item_id = $1 ORDER BY version DESC;

-- name: LatestOf :many
SELECT DISTINCT ON (item_id) * FROM lab_results
WHERE tenant_id = current_tenant_id() AND item_id = ANY(sqlc.arg(ids)::uuid[])
ORDER BY item_id, version DESC;

-- name: VerifiedOf :many
SELECT DISTINCT ON (item_id) * FROM lab_results
WHERE tenant_id = current_tenant_id() AND item_id = ANY(sqlc.arg(ids)::uuid[]) AND verified_at IS NOT NULL
ORDER BY item_id, version DESC;

-- name: AddResult :one
INSERT INTO lab_results (tenant_id, item_id, version, lines, remark, reason, abnormal, critical, entered_by, entered_at, verified_by, verified_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: VerifyResult :one
UPDATE lab_results SET verified_by = $2, verified_at = $3
WHERE tenant_id = current_tenant_id() AND id = $1 AND verified_at IS NULL
RETURNING *;

-- name: MoveItem :one
UPDATE lab_order_items SET status = $2, updated_at = $3
WHERE tenant_id = current_tenant_id() AND id = $1
RETURNING *;

-- name: ItemsOfOrder :many
SELECT * FROM lab_order_items WHERE tenant_id = current_tenant_id() AND order_id = $1 ORDER BY position;

-- name: MarkReported :exec
UPDATE lab_orders SET reported_at = $2 WHERE tenant_id = current_tenant_id() AND id = $1 AND reported_at IS NULL;

-- name: Criticals :many
SELECT r.* FROM lab_results r
JOIN lab_order_items i ON i.tenant_id = r.tenant_id AND i.id = r.item_id
WHERE r.tenant_id = current_tenant_id() AND r.critical AND i.branch_id = $1 AND r.entered_at >= sqlc.arg(since)
  AND r.version = (SELECT max(version) FROM lab_results x WHERE x.tenant_id = r.tenant_id AND x.item_id = r.item_id)
  AND NOT EXISTS (SELECT 1 FROM lab_critical_acks a WHERE a.tenant_id = r.tenant_id AND a.result_id = r.id)
ORDER BY r.entered_at DESC
LIMIT 100;

-- name: Result :one
SELECT * FROM lab_results WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Ack :execrows
INSERT INTO lab_critical_acks (tenant_id, result_id, ack_by, ack_at) VALUES (current_tenant_id(), $1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: MoveLabOrders :execrows
UPDATE lab_orders SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;
