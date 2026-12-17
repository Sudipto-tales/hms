-- name: NextMRN :one
INSERT INTO mrn_sequences (tenant_id, next) VALUES (current_tenant_id(), 2)
ON CONFLICT (tenant_id) DO UPDATE SET next = mrn_sequences.next + 1
RETURNING (next - 1)::bigint AS mrn;

-- name: ByClientKey :one
SELECT * FROM patients WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddPatient :one
INSERT INTO patients (tenant_id, mrn, name, dob, sex, blood_group, phone, address, allergies, chronic, home_branch_id, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING *;

-- name: Patient :one
SELECT * FROM patients WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockPatient :one
SELECT * FROM patients WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: EditPatient :exec
UPDATE patients SET name = $2, dob = $3, sex = $4, blood_group = $5, phone = $6, address = $7, allergies = $8, chronic = $9, temporary = false,
    version = version + 1, updated_at = now()
WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: SamePhone :many
SELECT * FROM patients WHERE tenant_id = current_tenant_id() AND phone = $1 ORDER BY created_at DESC LIMIT 5;

-- name: OwnPhone :many
SELECT * FROM patients WHERE tenant_id = current_tenant_id() AND phone = $1 AND NOT temporary AND merged_into IS NULL ORDER BY created_at LIMIT 20;

-- name: ByMRN :one
SELECT * FROM patients WHERE tenant_id = current_tenant_id() AND mrn = $1 AND NOT temporary AND merged_into IS NULL;

-- name: Recent :many
SELECT p.* FROM patients p
WHERE p.tenant_id = current_tenant_id()
  AND (NOT @insured::bool OR EXISTS (SELECT 1 FROM insurance_policies i WHERE i.tenant_id = p.tenant_id AND i.patient_id = p.id))
  AND (NOT @noconsent::bool OR NOT EXISTS (SELECT 1 FROM patient_consents c WHERE c.tenant_id = p.tenant_id AND c.patient_id = p.id AND c.purpose = 'care' AND c.withdrawn_at IS NULL))
ORDER BY p.created_at DESC LIMIT @lim::int;

-- Search (patients.search): only = >= < on text and = on ids, the operators row security lets use an index.
-- name: Candidates :many
SELECT patient_id FROM patient_search_terms
WHERE tenant_id = current_tenant_id() AND term >= @lo::text AND term < @hi::text LIMIT @lim::int;

-- name: Among :many
-- Fetch the few candidates first; otherwise Postgres may walk every patient newest-first.
WITH m AS MATERIALIZED (SELECT * FROM patients WHERE tenant_id = current_tenant_id() AND id = ANY(@ids::uuid[]))
SELECT p.* FROM m p
WHERE NOT EXISTS (
      SELECT 1 FROM unnest(@los::text[]) WITH ORDINALITY AS r(lo, n)
      WHERE NOT EXISTS (SELECT 1 FROM patient_search_terms t WHERE t.tenant_id = p.tenant_id AND t.patient_id = p.id
                        AND t.term >= r.lo AND t.term < (@his::text[])[r.n]))
  AND (NOT @insured::bool OR EXISTS (SELECT 1 FROM insurance_policies i WHERE i.tenant_id = p.tenant_id AND i.patient_id = p.id))
  AND (NOT @noconsent::bool OR NOT EXISTS (SELECT 1 FROM patient_consents c WHERE c.tenant_id = p.tenant_id AND c.patient_id = p.id AND c.purpose = 'care' AND c.withdrawn_at IS NULL))
ORDER BY p.created_at DESC LIMIT @lim::int;

-- name: Walk :many
SELECT p.* FROM patients p
WHERE p.tenant_id = current_tenant_id()
  AND NOT EXISTS (
      SELECT 1 FROM unnest(@los::text[]) WITH ORDINALITY AS r(lo, n)
      WHERE NOT EXISTS (SELECT 1 FROM patient_search_terms t WHERE t.tenant_id = p.tenant_id AND t.patient_id = p.id
                        AND t.term >= r.lo AND t.term < (@his::text[])[r.n]))
  AND (NOT @insured::bool OR EXISTS (SELECT 1 FROM insurance_policies i WHERE i.tenant_id = p.tenant_id AND i.patient_id = p.id))
  AND (NOT @noconsent::bool OR NOT EXISTS (SELECT 1 FROM patient_consents c WHERE c.tenant_id = p.tenant_id AND c.patient_id = p.id AND c.purpose = 'care' AND c.withdrawn_at IS NULL))
ORDER BY p.created_at DESC LIMIT @lim::int;

-- name: Counts :one
SELECT (SELECT count(*) FROM patients p WHERE p.tenant_id = current_tenant_id())::bigint AS total,
       (SELECT count(*) FROM patients p WHERE p.tenant_id = current_tenant_id() AND p.created_at >= @month_start::timestamptz)::bigint AS this_month,
       (SELECT count(*) FROM insurance_policies i WHERE i.tenant_id = current_tenant_id())::bigint AS insured,
       (SELECT count(*) FROM patient_consents c WHERE c.tenant_id = current_tenant_id() AND c.purpose = 'care' AND c.withdrawn_at IS NULL)::bigint AS consented;

-- name: Insured :many
SELECT patient_id, payer FROM insurance_policies WHERE tenant_id = current_tenant_id() AND patient_id = ANY(@ids::uuid[]);

-- name: CareConsented :many
SELECT patient_id FROM patient_consents WHERE tenant_id = current_tenant_id() AND purpose = 'care' AND withdrawn_at IS NULL AND patient_id = ANY(@ids::uuid[]);

-- name: Identifiers :many
SELECT * FROM patient_identifiers WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY kind;

-- name: SetIdentifier :exec
INSERT INTO patient_identifiers (tenant_id, patient_id, kind, last4, sealed, key_id, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, patient_id, kind) DO UPDATE SET last4 = EXCLUDED.last4, sealed = EXCLUDED.sealed, key_id = EXCLUDED.key_id,
    created_by = EXCLUDED.created_by, created_at = now();

-- name: DropIdentifier :execrows
DELETE FROM patient_identifiers WHERE tenant_id = current_tenant_id() AND patient_id = $1 AND kind = $2;

-- name: Kin :one
SELECT * FROM next_of_kin WHERE tenant_id = current_tenant_id() AND patient_id = $1;

-- name: SetKin :exec
INSERT INTO next_of_kin (tenant_id, patient_id, name, relation, phone) VALUES (current_tenant_id(), $1, $2, $3, $4)
ON CONFLICT (tenant_id, patient_id) DO UPDATE SET name = EXCLUDED.name, relation = EXCLUDED.relation, phone = EXCLUDED.phone;

-- name: DropKin :exec
DELETE FROM next_of_kin WHERE tenant_id = current_tenant_id() AND patient_id = $1;

-- name: Insurance :one
SELECT * FROM insurance_policies WHERE tenant_id = current_tenant_id() AND patient_id = $1;

-- name: SetInsurance :exec
INSERT INTO insurance_policies (tenant_id, patient_id, payer, policy_no) VALUES (current_tenant_id(), $1, $2, $3)
ON CONFLICT (tenant_id, patient_id) DO UPDATE SET payer = EXCLUDED.payer, policy_no = EXCLUDED.policy_no;

-- name: DropInsurance :exec
DELETE FROM insurance_policies WHERE tenant_id = current_tenant_id() AND patient_id = $1;

-- name: Consents :many
SELECT * FROM patient_consents WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY granted_at DESC;

-- name: Grant :exec
INSERT INTO patient_consents (tenant_id, patient_id, purpose, granted_by) VALUES (current_tenant_id(), $1, $2, $3)
ON CONFLICT (tenant_id, patient_id, purpose) WHERE withdrawn_at IS NULL DO NOTHING;

-- name: Withdraw :execrows
UPDATE patient_consents SET withdrawn_at = now(), withdrawn_by = $3
WHERE tenant_id = current_tenant_id() AND patient_id = $1 AND purpose = $2 AND withdrawn_at IS NULL;

-- name: Marketing :one
SELECT EXISTS (SELECT 1 FROM patient_consents WHERE tenant_id = current_tenant_id() AND patient_id = $1 AND purpose = 'marketing' AND withdrawn_at IS NULL);

-- name: PatientCount :one
SELECT count(*) FROM patients WHERE tenant_id = current_tenant_id();

-- name: Files :many
SELECT * FROM patient_files WHERE tenant_id = current_tenant_id() AND patient_id = $1 AND removed_at IS NULL ORDER BY uploaded_at DESC;

-- name: File :one
SELECT * FROM patient_files WHERE tenant_id = current_tenant_id() AND patient_id = $1 AND id = $2 AND removed_at IS NULL;

-- name: AddFile :one
INSERT INTO patient_files (tenant_id, patient_id, file_key, name, mime, size_bytes, uploaded_by) VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6) RETURNING *;

-- name: RemoveFile :execrows
UPDATE patient_files SET removed_at = now(), removed_by = $3
WHERE tenant_id = current_tenant_id() AND patient_id = $1 AND id = $2 AND removed_at IS NULL;

-- name: DropTerms :exec
DELETE FROM patient_search_terms WHERE tenant_id = current_tenant_id() AND patient_id = $1;

-- name: AddTerms :exec
INSERT INTO patient_search_terms (tenant_id, patient_id, term)
SELECT current_tenant_id(), @patient_id, unnest(@terms::text[]) ON CONFLICT DO NOTHING;

-- name: Many :many
SELECT * FROM patients WHERE tenant_id = current_tenant_id() AND id = ANY(@ids::uuid[]);

-- name: AddTemporary :one
INSERT INTO patients (tenant_id, mrn, name, dob, sex, phone, home_branch_id, client_key, created_by, temporary)
VALUES (current_tenant_id(), $1, $2, $3, $4, '', $5, $6, $7, true) RETURNING *;

-- name: MarkMerged :exec
UPDATE patients SET merged_into = $2, version = version + 1, updated_at = now() WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: AddMerge :exec
INSERT INTO patient_merges (tenant_id, from_id, into_id, moved, reason, by_user, at) VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6);

-- name: MergeOf :one
SELECT * FROM patient_merges WHERE tenant_id = current_tenant_id() AND from_id = $1;

-- name: MoveFiles :execrows
UPDATE patient_files SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;

-- name: MoveIdentifiers :execrows
UPDATE patient_identifiers f SET patient_id = @into_id WHERE f.tenant_id = current_tenant_id() AND f.patient_id = @from_id
  AND NOT EXISTS (SELECT 1 FROM patient_identifiers x WHERE x.tenant_id = f.tenant_id AND x.patient_id = @into_id AND x.kind = f.kind);

-- name: MoveKin :execrows
UPDATE next_of_kin f SET patient_id = @into_id WHERE f.tenant_id = current_tenant_id() AND f.patient_id = @from_id
  AND NOT EXISTS (SELECT 1 FROM next_of_kin x WHERE x.tenant_id = f.tenant_id AND x.patient_id = @into_id);

-- name: MoveInsurance :execrows
UPDATE insurance_policies f SET patient_id = @into_id WHERE f.tenant_id = current_tenant_id() AND f.patient_id = @from_id
  AND NOT EXISTS (SELECT 1 FROM insurance_policies x WHERE x.tenant_id = f.tenant_id AND x.patient_id = @into_id);

-- name: MergeAllergies :exec
UPDATE patients p SET allergies = left(trim(both ', ' FROM p.allergies || ', ' || @extra::text), 300), version = version + 1, updated_at = now()
WHERE p.tenant_id = current_tenant_id() AND p.id = @id AND @extra::text <> '' AND position(lower(@extra::text) IN lower(p.allergies)) = 0;

-- name: StartMerge :exec
SELECT set_config('hms.merge', 'on', true);

-- name: EndMerge :exec
SELECT set_config('hms.merge', '', true);
