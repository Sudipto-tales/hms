-- In-patient and Emergency (step 21): admissions with their bed stays (transfers), signed discharge
-- summaries in versions, emergency visits with bays and the on-call doctor, and the merge of an
-- emergency patient's temporary record into the real one.

-- An emergency patient may be registered with no phone and even no name; the record is temporary
-- until it is merged into the real patient (or completed). A merged record keeps its row, pointing
-- at the patient that now holds its data.
ALTER TABLE patients ADD COLUMN temporary boolean NOT NULL DEFAULT false;
ALTER TABLE patients ADD COLUMN merged_into uuid;
ALTER TABLE patients ADD FOREIGN KEY (tenant_id, merged_into) REFERENCES patients (tenant_id, id);
ALTER TABLE patients ADD CHECK (merged_into IS NULL OR temporary);
ALTER TABLE patients ADD CHECK (merged_into IS DISTINCT FROM id);
ALTER TABLE patients DROP CONSTRAINT patients_phone_check;
ALTER TABLE patients ADD CONSTRAINT patients_phone_check CHECK (phone ~ '^\+91[6-9][0-9]{9}$' OR temporary AND phone = '');

-- Signed and issued records never change; the one exception is moving them to the real patient
-- during a merge, which sets hms.merge for its own transaction and changes nothing but patient_id.
CREATE FUNCTION merging_only_patient() RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT coalesce(current_setting('hms.merge', true), '') = 'on'
$$;

CREATE OR REPLACE FUNCTION encounter_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND merging_only_patient() AND (to_jsonb(NEW) - 'patient_id') = (to_jsonb(OLD) - 'patient_id') THEN RETURN NEW; END IF;
    IF OLD.status = 'signed' THEN
        RAISE EXCEPTION 'a signed consultation cannot change' USING ERRCODE = 'P0001';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION prescription_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND merging_only_patient() AND (to_jsonb(NEW) - 'patient_id') = (to_jsonb(OLD) - 'patient_id') THEN RETURN NEW; END IF;
    IF TG_OP = 'DELETE' OR (to_jsonb(NEW) - 'status') <> (to_jsonb(OLD) - 'status')
       OR NOT (OLD.status = NEW.status OR OLD.status = 'issued' AND NEW.status IN ('sent', 'dispensed') OR OLD.status = 'sent' AND NEW.status = 'dispensed') THEN
        RAISE EXCEPTION 'an issued prescription cannot change' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION bill_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND merging_only_patient() AND (to_jsonb(NEW) - 'patient_id') = (to_jsonb(OLD) - 'patient_id') THEN RETURN NEW; END IF;
    RAISE EXCEPTION 'an issued bill can''t change' USING ERRCODE = 'P0001';
END $$;

CREATE OR REPLACE FUNCTION charge_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND merging_only_patient() AND (to_jsonb(NEW) - 'patient_id') = (to_jsonb(OLD) - 'patient_id') THEN RETURN NEW; END IF;
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'charges are never deleted' USING ERRCODE = 'P0001';
    END IF;
    IF (NEW.tenant_id, NEW.branch_id, NEW.patient_id, NEW.source, NEW.source_ref, NEW.visit_at, NEW.qty, NEW.rate_paise, NEW.exempt, NEW.tax_bp, NEW.description, NEW.code, NEW.created_at)
        IS DISTINCT FROM (OLD.tenant_id, OLD.branch_id, OLD.patient_id, OLD.source, OLD.source_ref, OLD.visit_at, OLD.qty, OLD.rate_paise, OLD.exempt, OLD.tax_bp, OLD.description, OLD.code, OLD.created_at) THEN
        RAISE EXCEPTION 'a charge''s amount can''t change' USING ERRCODE = 'P0001';
    END IF;
    IF OLD.status <> 'unbilled' AND NEW.status IS DISTINCT FROM OLD.status THEN
        RAISE EXCEPTION 'a billed or cancelled charge stays so' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION lab_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND merging_only_patient() AND (to_jsonb(NEW) - 'patient_id') = (to_jsonb(OLD) - 'patient_id') THEN RETURN NEW; END IF;
    RAISE EXCEPTION 'lab orders and samples never change' USING ERRCODE = 'P0001';
END $$;

-- rad_order_rules keeps its body: a merge update simply doesn't call it.
DROP TRIGGER rules ON rad_orders;
CREATE TRIGGER rules BEFORE DELETE ON rad_orders FOR EACH ROW EXECUTE FUNCTION rad_order_rules();
CREATE TRIGGER rules_update BEFORE UPDATE ON rad_orders FOR EACH ROW
    WHEN (NOT (merging_only_patient() AND (to_jsonb(NEW) - 'patient_id') = (to_jsonb(OLD) - 'patient_id')))
    EXECUTE FUNCTION rad_order_rules();

-- Append-only tables get an update right on patient_id alone, usable only during a merge.
CREATE FUNCTION patient_merge_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF merging_only_patient() AND (to_jsonb(NEW) - 'patient_id') = (to_jsonb(OLD) - 'patient_id') THEN RETURN NEW; END IF;
    RAISE EXCEPTION 'this record never changes' USING ERRCODE = 'P0001';
END $$;
CREATE TRIGGER merge_only BEFORE UPDATE ON stock_movements FOR EACH ROW EXECUTE FUNCTION patient_merge_only();
DROP TRIGGER sale_is_final ON pharmacy_sales;
CREATE TRIGGER merge_only BEFORE UPDATE ON pharmacy_sales FOR EACH ROW EXECUTE FUNCTION patient_merge_only();
GRANT UPDATE (patient_id) ON stock_movements, bills, payments TO hms_app;

-- Who was merged into whom, by whom, and how many rows each module moved.
CREATE TABLE patient_merges (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    from_id    uuid NOT NULL,
    into_id    uuid NOT NULL,
    moved      jsonb NOT NULL,
    reason     text NOT NULL CHECK (char_length(reason) BETWEEN 3 AND 200),
    by_user    uuid NOT NULL,
    at         timestamptz NOT NULL,
    UNIQUE (tenant_id, from_id),
    FOREIGN KEY (tenant_id, from_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, into_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, by_user) REFERENCES users (tenant_id, id)
);

ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill', 'lab', 'radiology', 'pharmacy', 'bed'));

CREATE TABLE ipd_sequences (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    kind      text NOT NULL CHECK (kind IN ('IP', 'ER')),
    last      bigint NOT NULL,
    PRIMARY KEY (tenant_id, kind)
);

-- Emergency bays of a branch, and its on-call doctor (alerted for P1/P2).
CREATE TABLE er_bays (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    branch_id  uuid NOT NULL,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 20),
    position   int NOT NULL CHECK (position BETWEEN 0 AND 99),
    active     boolean NOT NULL DEFAULT true,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);
CREATE UNIQUE INDEX er_bays_name ON er_bays (tenant_id, branch_id, lower(name));

CREATE TABLE er_settings (
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    branch_id  uuid NOT NULL,
    oncall_id  uuid,
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, branch_id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, oncall_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, updated_by) REFERENCES users (tenant_id, id)
);

CREATE TABLE er_visits (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    branch_id   uuid NOT NULL,
    number      text NOT NULL CHECK (number ~ '^ER-[0-9]{6,}$'),
    patient_id  uuid NOT NULL,
    arrival     text NOT NULL CHECK (arrival IN ('walk_in', 'ambulance', 'police', 'referred')),
    triage      smallint NOT NULL CHECK (triage BETWEEN 1 AND 5),
    complaint   text NOT NULL CHECK (char_length(complaint) BETWEEN 2 AND 200),
    vitals      text NOT NULL DEFAULT '' CHECK (char_length(vitals) <= 120),
    mlc         boolean NOT NULL DEFAULT false, -- medico-legal case
    status      text NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'resus', 'treating', 'admitted', 'discharged', 'referred', 'lama', 'died')),
    bay_id      uuid,
    doctor_id   uuid,
    outcome_note text NOT NULL DEFAULT '' CHECK (char_length(outcome_note) <= 300),
    arrived_at  timestamptz NOT NULL,
    seen_at     timestamptz, -- first given a bay and doctor (door-to-doctor)
    closed_at   timestamptz,
    client_key  uuid NOT NULL,
    created_by  uuid NOT NULL,
    version     int NOT NULL DEFAULT 1,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK ((status IN ('waiting', 'resus', 'treating')) = (closed_at IS NULL)),
    CHECK (status = 'waiting' OR seen_at IS NOT NULL),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, bay_id) REFERENCES er_bays (tenant_id, id),
    FOREIGN KEY (tenant_id, doctor_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
-- One patient per bay, and one open emergency visit per patient.
CREATE UNIQUE INDEX er_bay_taken ON er_visits (tenant_id, bay_id) WHERE closed_at IS NULL AND bay_id IS NOT NULL;
CREATE UNIQUE INDEX er_open_patient ON er_visits (tenant_id, patient_id) WHERE closed_at IS NULL;
CREATE INDEX er_visits_board ON er_visits (tenant_id, branch_id, arrived_at DESC);

CREATE TABLE admissions (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    branch_id     uuid NOT NULL,
    number        text NOT NULL CHECK (number ~ '^IP-[0-9]{6,}$'),
    patient_id    uuid NOT NULL,
    bed_id        uuid NOT NULL, -- the bed now (or at discharge)
    doctor_id     uuid NOT NULL,
    reason        text NOT NULL CHECK (char_length(reason) BETWEEN 3 AND 200),
    er_visit_id   uuid,
    status        text NOT NULL DEFAULT 'admitted' CHECK (status IN ('admitted', 'advised', 'discharged')),
    admitted_at   timestamptz NOT NULL,
    advised_at    timestamptz,
    discharged_at timestamptz,
    discharge_kind text CHECK (discharge_kind IN ('recovered', 'referred', 'lama', 'died')),
    client_key    uuid NOT NULL,
    created_by    uuid NOT NULL,
    version       int NOT NULL DEFAULT 1,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK ((status = 'discharged') = (discharged_at IS NOT NULL AND discharge_kind IS NOT NULL)),
    CHECK (status = 'admitted' OR advised_at IS NOT NULL OR status = 'discharged'),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, bed_id) REFERENCES beds (tenant_id, id),
    FOREIGN KEY (tenant_id, doctor_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, er_visit_id) REFERENCES er_visits (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
-- A bed holds one patient, and a patient lies in one bed.
CREATE UNIQUE INDEX admission_bed ON admissions (tenant_id, bed_id) WHERE status <> 'discharged';
CREATE UNIQUE INDEX admission_patient ON admissions (tenant_id, patient_id) WHERE status <> 'discharged';
CREATE INDEX admissions_recent ON admissions (tenant_id, branch_id, admitted_at DESC);
-- Foreign-key checks on patients and the merge's "WHERE patient_id = …" need these.
CREATE INDEX admissions_of_patient ON admissions (tenant_id, patient_id);
CREATE INDEX er_visits_of_patient ON er_visits (tenant_id, patient_id);
CREATE INDEX patients_merged_into ON patients (tenant_id, merged_into) WHERE merged_into IS NOT NULL;
CREATE INDEX patient_merges_from ON patient_merges (tenant_id, from_id);
CREATE INDEX patient_merges_into ON patient_merges (tenant_id, into_id);
CREATE INDEX pharmacy_sales_patient ON pharmacy_sales (tenant_id, patient_id) WHERE patient_id IS NOT NULL;
CREATE INDEX stock_movements_patient ON stock_movements (tenant_id, patient_id) WHERE patient_id IS NOT NULL;
CREATE INDEX payments_patient ON payments (tenant_id, patient_id);

-- Each bed an admission used, with when; bed-days are billed from these.
CREATE TABLE bed_stays (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    admission_id uuid NOT NULL,
    bed_id       uuid NOT NULL,
    ward_id      uuid NOT NULL,
    from_at      timestamptz NOT NULL,
    to_at        timestamptz,
    reason       text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
    by_user      uuid NOT NULL,
    UNIQUE (tenant_id, id),
    CHECK (to_at IS NULL OR to_at >= from_at),
    FOREIGN KEY (tenant_id, admission_id) REFERENCES admissions (tenant_id, id),
    FOREIGN KEY (tenant_id, bed_id) REFERENCES beds (tenant_id, id),
    FOREIGN KEY (tenant_id, ward_id) REFERENCES wards (tenant_id, id),
    FOREIGN KEY (tenant_id, by_user) REFERENCES users (tenant_id, id)
);
CREATE UNIQUE INDEX bed_stays_open ON bed_stays (tenant_id, admission_id) WHERE to_at IS NULL;
CREATE INDEX bed_stays_of ON bed_stays (tenant_id, admission_id, from_at);

-- Discharge summaries: each change is a new signed version; the newest is the one printed.
CREATE TABLE discharge_summaries (
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    admission_id uuid NOT NULL,
    version      int NOT NULL CHECK (version BETWEEN 1 AND 50),
    diagnosis    text NOT NULL CHECK (char_length(diagnosis) BETWEEN 2 AND 500),
    course       text NOT NULL DEFAULT '' CHECK (char_length(course) <= 4000),
    procedures   text NOT NULL DEFAULT '' CHECK (char_length(procedures) <= 1000),
    condition    text NOT NULL DEFAULT '' CHECK (char_length(condition) <= 300),
    medications  text NOT NULL DEFAULT '' CHECK (char_length(medications) <= 2000),
    advice       text NOT NULL DEFAULT '' CHECK (char_length(advice) <= 1000),
    follow_up    text NOT NULL DEFAULT '' CHECK (char_length(follow_up) <= 200),
    change_reason text NOT NULL DEFAULT '' CHECK (char_length(change_reason) <= 200),
    signed_by    uuid NOT NULL,
    signed_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, admission_id, version),
    CHECK (version = 1 OR char_length(change_reason) >= 3),
    FOREIGN KEY (tenant_id, admission_id) REFERENCES admissions (tenant_id, id),
    FOREIGN KEY (tenant_id, signed_by) REFERENCES users (tenant_id, id)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['patient_merges', 'ipd_sequences', 'er_bays', 'er_settings', 'er_visits', 'admissions', 'bed_stays', 'discharge_summaries'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT ON %I TO hms_app', t);
    END LOOP;
END $$;
-- Merges and signed summaries are append-only.
GRANT UPDATE ON ipd_sequences, er_bays, er_settings, er_visits, admissions, bed_stays TO hms_app;
