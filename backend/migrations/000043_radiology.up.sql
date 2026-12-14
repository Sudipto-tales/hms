-- Radiology (step 19c): imaging orders, the scan's images and the signed report.
-- An order is one study (an X-ray of the chest, a CT of the head). Its price is one service of the
-- price list; its report is signed in versions, like lab results, and never changes once signed.

CREATE TABLE rad_sequences (
    tenant_id uuid PRIMARY KEY REFERENCES tenants(id),
    last      bigint NOT NULL
);

CREATE TABLE rad_orders (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants(id),
    number         text NOT NULL CHECK (number ~ '^RAD-[0-9]{6,}$'),
    branch_id      uuid NOT NULL,
    patient_id     uuid NOT NULL,
    encounter_id   uuid,
    visit_id       uuid,
    doctor_id      uuid,
    outside_doctor text NOT NULL DEFAULT '' CHECK (char_length(outside_doctor) <= 80),
    modality       text NOT NULL CHECK (modality IN ('xray', 'ct', 'mri', 'usg', 'other')),
    study          text NOT NULL CHECK (char_length(study) BETWEEN 1 AND 80),
    tariff_id      uuid,          -- the price-list service billed; none when Billing is off
    contrast       boolean NOT NULL DEFAULT false,
    priority       text NOT NULL CHECK (priority IN ('routine', 'urgent')),
    slot_at        timestamptz NOT NULL,
    room           text NOT NULL DEFAULT '' CHECK (char_length(room) <= 40),
    note           text NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    status         text NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled', 'scanning', 'awaiting_report', 'reported', 'cancelled')),
    cancel_reason  text NOT NULL DEFAULT '' CHECK (char_length(cancel_reason) <= 200),
    client_key     uuid NOT NULL,
    created_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK (doctor_id IS NULL OR outside_doctor = ''),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, encounter_id) REFERENCES encounters (tenant_id, id),
    FOREIGN KEY (tenant_id, doctor_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, tariff_id) REFERENCES settings_tariffs (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX rad_orders_worklist ON rad_orders (tenant_id, branch_id, status, updated_at DESC);
CREATE INDEX rad_orders_of_patient ON rad_orders (tenant_id, patient_id, created_at DESC);

-- Only the status may move, forward; what was ordered never changes; nothing is deleted.
CREATE FUNCTION rad_order_rules() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    steps text[] := ARRAY['scheduled', 'scanning', 'awaiting_report', 'reported'];
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'imaging orders are never deleted' USING ERRCODE = 'P0001';
    END IF;
    IF (to_jsonb(NEW) - ARRAY['status', 'cancel_reason', 'updated_at']) IS DISTINCT FROM (to_jsonb(OLD) - ARRAY['status', 'cancel_reason', 'updated_at']) THEN
        RAISE EXCEPTION 'an imaging order can''t change' USING ERRCODE = 'P0001';
    END IF;
    IF OLD.status IN ('reported', 'cancelled') AND NEW.status IS DISTINCT FROM OLD.status THEN
        RAISE EXCEPTION 'a reported or cancelled study stays so' USING ERRCODE = 'P0001';
    END IF;
    IF NEW.status = 'cancelled' AND OLD.status <> 'scheduled' AND OLD.status <> 'cancelled' THEN
        RAISE EXCEPTION 'only a scheduled study can be cancelled' USING ERRCODE = 'P0001';
    END IF;
    IF NEW.status <> 'cancelled' AND array_position(steps, NEW.status) < array_position(steps, OLD.status) THEN
        RAISE EXCEPTION 'a study only moves forward' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER rules BEFORE UPDATE OR DELETE ON rad_orders FOR EACH ROW EXECUTE FUNCTION rad_order_rules();

-- Images of a study, uploaded during or after the scan; staff only.
CREATE TABLE rad_images (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    order_id    uuid NOT NULL,
    file_key    text NOT NULL UNIQUE,
    mime        text NOT NULL CHECK (mime IN ('application/pdf', 'image/png', 'image/jpeg')),
    size_bytes  bigint NOT NULL CHECK (size_bytes > 0),
    uploaded_by uuid NOT NULL,
    uploaded_at timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES rad_orders (tenant_id, id),
    FOREIGN KEY (tenant_id, uploaded_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX rad_images_of_order ON rad_images (tenant_id, order_id);

-- A signed report version: never changed. A later version (addendum or correction) carries a reason.
CREATE TABLE rad_reports (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    order_id   uuid NOT NULL,
    version    smallint NOT NULL CHECK (version BETWEEN 1 AND 99),
    findings   text NOT NULL CHECK (char_length(findings) BETWEEN 1 AND 4000),
    impression text NOT NULL CHECK (char_length(impression) BETWEEN 1 AND 1000),
    critical   boolean NOT NULL,
    reason     text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
    signed_by  uuid NOT NULL,
    signed_at  timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, order_id, version),
    CHECK (version = 1 OR reason <> ''),
    FOREIGN KEY (tenant_id, order_id) REFERENCES rad_orders (tenant_id, id),
    FOREIGN KEY (tenant_id, signed_by) REFERENCES users (tenant_id, id)
);

CREATE TABLE rad_critical_acks (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    report_id uuid NOT NULL,
    ack_by    uuid NOT NULL,
    ack_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, report_id),
    FOREIGN KEY (tenant_id, report_id) REFERENCES rad_reports (tenant_id, id),
    FOREIGN KEY (tenant_id, ack_by) REFERENCES users (tenant_id, id)
);

CREATE FUNCTION rad_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'signed imaging records never change' USING ERRCODE = 'P0001';
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON rad_reports FOR EACH ROW EXECUTE FUNCTION rad_is_final();
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON rad_critical_acks FOR EACH ROW EXECUTE FUNCTION rad_is_final();
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON rad_images FOR EACH ROW EXECUTE FUNCTION rad_is_final();

ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill', 'lab', 'radiology'));

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['rad_sequences', 'rad_orders', 'rad_images', 'rad_reports', 'rad_critical_acks'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hms_app', t);
    END LOOP;
END $$;
