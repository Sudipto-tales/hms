-- name: NextNo :one
INSERT INTO ipd_sequences (tenant_id, kind, last) VALUES (current_tenant_id(), $1, 1)
ON CONFLICT (tenant_id, kind) DO UPDATE SET last = ipd_sequences.last + 1
RETURNING last;

-- name: AdmissionByKey :one
SELECT * FROM admissions WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddAdmission :one
INSERT INTO admissions (tenant_id, branch_id, number, patient_id, bed_id, doctor_id, reason, er_visit_id, admitted_at, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING *;

-- name: Admission :one
SELECT * FROM admissions WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockAdmission :one
SELECT * FROM admissions WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: OpenAdmissions :many
SELECT * FROM admissions WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND status <> 'discharged' ORDER BY admitted_at;

-- name: RecentDischarges :many
SELECT * FROM admissions WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND status = 'discharged' AND discharged_at >= $2
ORDER BY discharged_at DESC LIMIT 100;

-- name: AllOpen :many
SELECT * FROM admissions WHERE tenant_id = current_tenant_id() AND status <> 'discharged';

-- name: AdmissionsOfPatient :many
SELECT * FROM admissions WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY admitted_at DESC LIMIT 50;

-- name: MoveBed :exec
UPDATE admissions SET bed_id = $2, version = version + 1 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Advise :exec
UPDATE admissions SET status = 'advised', advised_at = $2, version = version + 1 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Discharge :exec
UPDATE admissions SET status = 'discharged', discharged_at = $2, discharge_kind = $3, advised_at = coalesce(advised_at, $2), version = version + 1
WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: AddStay :exec
INSERT INTO bed_stays (tenant_id, admission_id, bed_id, ward_id, from_at, reason, by_user) VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6);

-- name: EndStay :exec
UPDATE bed_stays SET to_at = $2 WHERE tenant_id = current_tenant_id() AND admission_id = $1 AND to_at IS NULL;

-- name: Stays :many
SELECT * FROM bed_stays WHERE tenant_id = current_tenant_id() AND admission_id = $1 ORDER BY from_at, id;

-- name: Summaries :many
SELECT * FROM discharge_summaries WHERE tenant_id = current_tenant_id() AND admission_id = $1 ORDER BY version DESC;

-- name: AddSummary :exec
INSERT INTO discharge_summaries (tenant_id, admission_id, version, diagnosis, course, procedures, condition, medications, advice, follow_up, change_reason, signed_by, signed_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: MovePatientAdmissions :execrows
UPDATE admissions SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;

-- name: MovePatientVisits :execrows
UPDATE er_visits SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;

-- name: Bays :many
SELECT * FROM er_bays WHERE tenant_id = current_tenant_id() AND branch_id = $1 ORDER BY position, name;

-- name: LockBay :one
SELECT * FROM er_bays WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: AddBay :one
INSERT INTO er_bays (tenant_id, branch_id, name, position)
VALUES (current_tenant_id(), $1, $2, (SELECT count(*) FROM er_bays b WHERE b.tenant_id = current_tenant_id() AND b.branch_id = $1)::int)
RETURNING id;

-- name: SetBayActive :exec
UPDATE er_bays SET active = $2 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: ERSettings :one
SELECT * FROM er_settings WHERE tenant_id = current_tenant_id() AND branch_id = $1;

-- name: SetOnCall :exec
INSERT INTO er_settings (tenant_id, branch_id, oncall_id, updated_by, updated_at) VALUES (current_tenant_id(), $1, $2, $3, $4)
ON CONFLICT (tenant_id, branch_id) DO UPDATE SET oncall_id = $2, updated_by = $3, updated_at = $4;

-- name: VisitByKey :one
SELECT * FROM er_visits WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddVisit :one
INSERT INTO er_visits (tenant_id, branch_id, number, patient_id, arrival, triage, complaint, vitals, mlc, arrived_at, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING *;

-- name: Visit :one
SELECT * FROM er_visits WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockVisit :one
SELECT * FROM er_visits WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: ActiveVisits :many
SELECT * FROM er_visits WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND closed_at IS NULL ORDER BY triage, arrived_at;

-- name: ClosedSince :many
SELECT * FROM er_visits WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND closed_at >= $2 ORDER BY closed_at DESC LIMIT 200;

-- name: SeenSince :many
SELECT arrived_at, seen_at FROM er_visits WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND arrived_at >= $2 AND seen_at IS NOT NULL;

-- name: Assign :exec
UPDATE er_visits SET bay_id = $2, doctor_id = $3, status = $4, seen_at = coalesce(seen_at, $5), version = version + 1
WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Retriage :exec
UPDATE er_visits SET triage = $2, vitals = $3, status = $4, version = version + 1 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: CloseVisit :exec
UPDATE er_visits SET status = $2, outcome_note = $3, closed_at = $4, seen_at = coalesce(seen_at, $4), version = version + 1
WHERE tenant_id = current_tenant_id() AND id = $1;
