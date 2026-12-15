-- name: Open :one
INSERT INTO encounters (tenant_id, branch_id, patient_id, doctor_id, appointment_id)
VALUES (current_tenant_id(), $1, $2, $3, $4)
ON CONFLICT (tenant_id, appointment_id) DO NOTHING
RETURNING *;

-- name: ByAppointment :one
SELECT * FROM encounters WHERE tenant_id = current_tenant_id() AND appointment_id = $1;

-- name: ByAppointments :many
SELECT * FROM encounters WHERE tenant_id = current_tenant_id() AND appointment_id = ANY(@ids::uuid[]);

-- name: Encounter :one
SELECT * FROM encounters WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockEncounter :one
SELECT * FROM encounters WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: OfPatient :many
SELECT * FROM encounters WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY created_at DESC LIMIT 100;

-- name: SaveDraft :one
UPDATE encounters SET bp_systolic = $2, bp_diastolic = $3, pulse = $4, temp_f10 = $5, spo2 = $6, weight_kg10 = $7,
    complaint = $8, history = $9, exam = $10, plan = $11, rev = rev + 1, updated_at = now()
WHERE tenant_id = current_tenant_id() AND id = $1
RETURNING rev;

-- name: Sign :exec
UPDATE encounters SET status = 'signed', signed_at = now(), signed_by = $2, updated_at = now()
WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Diagnoses :many
SELECT d.encounter_id, d.code, c.title, d.kind FROM encounter_diagnoses d JOIN icd10_codes c ON c.code = d.code
WHERE d.tenant_id = current_tenant_id() AND d.encounter_id = ANY(@ids::uuid[])
ORDER BY d.encounter_id, d.position;

-- name: ClearDiagnoses :exec
DELETE FROM encounter_diagnoses WHERE tenant_id = current_tenant_id() AND encounter_id = $1;

-- name: AddDiagnosis :exec
INSERT INTO encounter_diagnoses (tenant_id, encounter_id, code, kind, position) VALUES (current_tenant_id(), $1, $2, $3, $4);

-- name: KnownCodes :many
SELECT code FROM icd10_codes WHERE code = ANY(@codes::text[]);

-- name: SearchCodes :many
SELECT code, title FROM icd10_codes
WHERE search LIKE '%' || @needle::text || '%'
ORDER BY (code ILIKE @needle::text || '%') DESC, code
LIMIT 20;

-- name: Addenda :many
SELECT * FROM encounter_addenda WHERE tenant_id = current_tenant_id() AND encounter_id = $1 ORDER BY version;

-- name: AddendumByKey :one
SELECT * FROM encounter_addenda WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddAddendum :one
INSERT INTO encounter_addenda (tenant_id, encounter_id, version, body, by_user, client_key)
VALUES (current_tenant_id(), $1, (SELECT coalesce(max(version), 1) + 1 FROM encounter_addenda a WHERE a.tenant_id = current_tenant_id() AND a.encounter_id = $1), $2, $3, $4)
RETURNING *;

-- name: MoveEncounters :execrows
UPDATE encounters SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;
