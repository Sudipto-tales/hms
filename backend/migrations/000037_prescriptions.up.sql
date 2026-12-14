-- Prescriptions (step 16b): typed from the item list, or a photo/scan of the doctor's paper.
-- An issued prescription never changes; only its status moves on (pharmacy, step 20).

CREATE TABLE rx_sequences (
    tenant_id uuid PRIMARY KEY REFERENCES tenants(id),
    last      bigint NOT NULL
);

CREATE TABLE prescriptions (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    number        text NOT NULL CHECK (number ~ '^RX-[0-9]{6,}$'),
    branch_id     uuid NOT NULL,
    patient_id    uuid NOT NULL,
    encounter_id  uuid, -- typed during a consultation
    kind          text NOT NULL CHECK (kind IN ('typed', 'scan')),
    doctor_id     uuid, -- who wrote it; NULL with outside_doctor for a paper from outside
    outside_doctor text NOT NULL DEFAULT '' CHECK (char_length(outside_doctor) <= 80),
    diagnosis     text NOT NULL DEFAULT '' CHECK (char_length(diagnosis) <= 200),
    advice        text NOT NULL DEFAULT '' CHECK (char_length(advice) <= 1000),
    status        text NOT NULL DEFAULT 'issued' CHECK (status IN ('issued', 'sent', 'dispensed')),
    client_key    uuid NOT NULL,
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK ((doctor_id IS NULL) <> (outside_doctor = '')),
    CHECK (kind = 'scan' OR doctor_id IS NOT NULL),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, encounter_id) REFERENCES encounters (tenant_id, id),
    FOREIGN KEY (tenant_id, doctor_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX prescriptions_of_patient ON prescriptions (tenant_id, patient_id, created_at DESC);
CREATE INDEX prescriptions_recent ON prescriptions (tenant_id, branch_id, created_at DESC);

CREATE TABLE medication_orders (
    tenant_id       uuid NOT NULL REFERENCES tenants(id),
    prescription_id uuid NOT NULL,
    position        smallint NOT NULL CHECK (position BETWEEN 0 AND 29),
    item_id         uuid, -- from the item list; NULL when typed freely
    drug            text NOT NULL CHECK (char_length(drug) BETWEEN 1 AND 160),
    frequency       text NOT NULL CHECK (char_length(frequency) BETWEEN 1 AND 40),
    duration        text NOT NULL CHECK (char_length(duration) BETWEEN 1 AND 40),
    note            text NOT NULL DEFAULT '' CHECK (char_length(note) <= 120),
    PRIMARY KEY (tenant_id, prescription_id, position),
    FOREIGN KEY (tenant_id, prescription_id) REFERENCES prescriptions (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id)
);

-- Photo or scan pages. Uploaded first (prescription_id NULL), then attached when the prescription is saved.
CREATE TABLE rx_pages (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       uuid NOT NULL REFERENCES tenants(id),
    prescription_id uuid,
    position        smallint CHECK (position BETWEEN 0 AND 9),
    file_key        text NOT NULL UNIQUE,
    mime            text NOT NULL CHECK (mime IN ('application/pdf', 'image/png', 'image/jpeg')),
    size_bytes      bigint NOT NULL CHECK (size_bytes > 0),
    uploaded_by     uuid NOT NULL,
    uploaded_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, prescription_id, position),
    CHECK ((prescription_id IS NULL) = (position IS NULL)),
    FOREIGN KEY (tenant_id, prescription_id) REFERENCES prescriptions (tenant_id, id),
    FOREIGN KEY (tenant_id, uploaded_by) REFERENCES users (tenant_id, id)
);

-- Issued means final: only the status may move forward.
CREATE FUNCTION prescription_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR (to_jsonb(NEW) - 'status') <> (to_jsonb(OLD) - 'status')
       OR NOT (OLD.status = NEW.status OR OLD.status = 'issued' AND NEW.status IN ('sent', 'dispensed') OR OLD.status = 'sent' AND NEW.status = 'dispensed') THEN
        RAISE EXCEPTION 'an issued prescription cannot change' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON prescriptions FOR EACH ROW EXECUTE FUNCTION prescription_is_final();

CREATE FUNCTION rx_child_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'an issued prescription cannot change' USING ERRCODE = 'P0001';
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON medication_orders FOR EACH ROW EXECUTE FUNCTION rx_child_is_final();

-- A page is attached once; after that it never changes.
CREATE FUNCTION rx_page_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' AND OLD.prescription_id IS NULL THEN RETURN OLD; END IF;
    IF TG_OP = 'UPDATE' AND OLD.prescription_id IS NULL AND (to_jsonb(NEW) - 'prescription_id' - 'position') = (to_jsonb(OLD) - 'prescription_id' - 'position') THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'an issued prescription cannot change' USING ERRCODE = 'P0001';
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON rx_pages FOR EACH ROW EXECUTE FUNCTION rx_page_rules();

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['rx_sequences', 'prescriptions', 'medication_orders', 'rx_pages'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hms_app', t);
    END LOOP;
END $$;
GRANT DELETE ON rx_pages TO hms_app;
