-- name: NextNumber :one
INSERT INTO rx_sequences (tenant_id, last) VALUES (current_tenant_id(), 1)
ON CONFLICT (tenant_id) DO UPDATE SET last = rx_sequences.last + 1
RETURNING last;

-- name: ByClientKey :one
SELECT * FROM prescriptions WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: Add :one
INSERT INTO prescriptions (tenant_id, number, branch_id, patient_id, encounter_id, kind, doctor_id, outside_doctor, diagnosis, advice, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: AddLine :exec
INSERT INTO medication_orders (tenant_id, prescription_id, position, item_id, drug, frequency, duration, note)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7);

-- name: Prescription :one
SELECT * FROM prescriptions WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Recent :many
SELECT * FROM prescriptions
WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND created_at >= @since::timestamptz
    AND (sqlc.narg(doctor)::uuid IS NULL OR doctor_id = sqlc.narg(doctor)::uuid)
ORDER BY created_at DESC LIMIT 300;

-- name: OfPatient :many
SELECT * FROM prescriptions WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY created_at DESC LIMIT 100;

-- name: OfEncounter :many
SELECT * FROM prescriptions WHERE tenant_id = current_tenant_id() AND encounter_id = $1 ORDER BY created_at;

-- name: Lines :many
SELECT * FROM medication_orders WHERE tenant_id = current_tenant_id() AND prescription_id = ANY(@ids::uuid[]) ORDER BY prescription_id, position;

-- name: AddPage :one
INSERT INTO rx_pages (tenant_id, file_key, mime, size_bytes, uploaded_by) VALUES (current_tenant_id(), $1, $2, $3, $4) RETURNING *;

-- name: LockLoosePage :one
SELECT * FROM rx_pages WHERE tenant_id = current_tenant_id() AND id = $1 AND prescription_id IS NULL FOR UPDATE;

-- name: AttachPage :exec
UPDATE rx_pages SET prescription_id = $2, position = $3 WHERE tenant_id = current_tenant_id() AND id = $1 AND prescription_id IS NULL;

-- name: Pages :many
SELECT * FROM rx_pages WHERE tenant_id = current_tenant_id() AND prescription_id = ANY(@ids::uuid[]) ORDER BY prescription_id, position;

-- name: Page :one
SELECT * FROM rx_pages WHERE tenant_id = current_tenant_id() AND prescription_id = $1 AND position = $2;

-- name: LockPrescription :one
SELECT * FROM prescriptions WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: Waiting :many
-- Prescriptions at a branch the pharmacy hasn't dispensed yet.
SELECT * FROM prescriptions
WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND status IN ('issued', 'sent') AND created_at >= @since::timestamptz
ORDER BY created_at DESC LIMIT 300;

-- name: SetStatus :exec
UPDATE prescriptions SET status = $2 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: MovePrescriptions :execrows
UPDATE prescriptions SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;
