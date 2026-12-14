-- Laboratory (step 19a): the hospital's test list, orders, and samples.
-- Prices stay in the price list (settings_tariffs); each test points at one.
-- Parameters and their reference ranges live on the test as JSON: results (19b) copy what they
-- used, so editing a test never changes a past report.

CREATE TABLE lab_tests (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{0,19}$'),
    name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    section     text NOT NULL CHECK (char_length(section) BETWEEN 1 AND 40),
    sample      text NOT NULL CHECK (sample IN ('blood', 'serum', 'plasma', 'urine', 'stool', 'swab', 'sputum', 'fluid', 'other')),
    tariff_id   uuid NOT NULL,
    tat_hours   smallint NOT NULL CHECK (tat_hours BETWEEN 1 AND 720),
    parameters  jsonb NOT NULL CHECK (jsonb_typeof(parameters) = 'array' AND jsonb_array_length(parameters) BETWEEN 1 AND 40),
    active      boolean NOT NULL DEFAULT true,
    updated_by  uuid NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, code),
    FOREIGN KEY (tenant_id, tariff_id) REFERENCES settings_tariffs (tenant_id, id),
    FOREIGN KEY (tenant_id, updated_by) REFERENCES users (tenant_id, id)
);

-- Gap-free numbers per hospital: kind 'order' (LAB-000001) and 'sample' (S00000001).
CREATE TABLE lab_sequences (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    kind      text NOT NULL CHECK (kind IN ('order', 'sample')),
    last      bigint NOT NULL,
    PRIMARY KEY (tenant_id, kind)
);

CREATE TABLE lab_orders (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants(id),
    number         text NOT NULL CHECK (number ~ '^LAB-[0-9]{6,}$'),
    branch_id      uuid NOT NULL,
    patient_id     uuid NOT NULL,
    encounter_id   uuid,          -- ordered during a consultation
    visit_id       uuid,          -- that consultation's appointment, so the bill groups it
    doctor_id      uuid,          -- the hospital's doctor who asked for it
    outside_doctor text NOT NULL DEFAULT '' CHECK (char_length(outside_doctor) <= 80),
    priority       text NOT NULL CHECK (priority IN ('routine', 'urgent')),
    note           text NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    client_key     uuid NOT NULL,
    created_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK (doctor_id IS NULL OR outside_doctor = ''),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, encounter_id) REFERENCES encounters (tenant_id, id),
    FOREIGN KEY (tenant_id, doctor_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX lab_orders_of_patient ON lab_orders (tenant_id, patient_id, created_at DESC);

-- One tube or container: the tests of one order that take the same kind of sample share it.
CREATE TABLE lab_samples (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    number       text NOT NULL CHECK (number ~ '^S[0-9]{8,}$'),
    order_id     uuid NOT NULL,
    sample       text NOT NULL,
    collected_by uuid NOT NULL,
    collected_at timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, order_id, sample),
    FOREIGN KEY (tenant_id, order_id) REFERENCES lab_orders (tenant_id, id),
    FOREIGN KEY (tenant_id, collected_by) REFERENCES users (tenant_id, id)
);

-- One test of an order. Name, section and sample are copied: the test list may change later.
CREATE TABLE lab_order_items (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    order_id      uuid NOT NULL,
    branch_id     uuid NOT NULL,
    position      smallint NOT NULL CHECK (position BETWEEN 0 AND 29),
    test_id       uuid NOT NULL,
    code          text NOT NULL,
    name          text NOT NULL,
    section       text NOT NULL,
    sample        text NOT NULL,
    status        text NOT NULL DEFAULT 'ordered' CHECK (status IN ('ordered', 'collected', 'processing', 'review', 'released', 'cancelled')),
    sample_id     uuid,
    started_by    uuid,
    started_at    timestamptz,
    cancel_reason text NOT NULL DEFAULT '' CHECK (char_length(cancel_reason) <= 200),
    cancelled_by  uuid,
    cancelled_at  timestamptz,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, order_id, position),
    UNIQUE (tenant_id, order_id, test_id),
    CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL)),
    CHECK (status IN ('ordered', 'cancelled') OR sample_id IS NOT NULL),
    FOREIGN KEY (tenant_id, order_id) REFERENCES lab_orders (tenant_id, id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, test_id) REFERENCES lab_tests (tenant_id, id),
    FOREIGN KEY (tenant_id, sample_id) REFERENCES lab_samples (tenant_id, id),
    FOREIGN KEY (tenant_id, started_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, cancelled_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX lab_items_worklist ON lab_order_items (tenant_id, branch_id, status, updated_at DESC);

-- An item only moves forward; what was ordered never changes; cancelled and released are final.
CREATE FUNCTION lab_item_rules() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    steps text[] := ARRAY['ordered', 'collected', 'processing', 'review', 'released'];
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'lab orders are never deleted' USING ERRCODE = 'P0001';
    END IF;
    IF (NEW.tenant_id, NEW.order_id, NEW.branch_id, NEW.position, NEW.test_id, NEW.code, NEW.name, NEW.section, NEW.sample)
        IS DISTINCT FROM (OLD.tenant_id, OLD.order_id, OLD.branch_id, OLD.position, OLD.test_id, OLD.code, OLD.name, OLD.section, OLD.sample) THEN
        RAISE EXCEPTION 'an ordered test can''t change' USING ERRCODE = 'P0001';
    END IF;
    IF OLD.status IN ('released', 'cancelled') AND NEW.status IS DISTINCT FROM OLD.status THEN
        RAISE EXCEPTION 'a released or cancelled test stays so' USING ERRCODE = 'P0001';
    END IF;
    IF NEW.status <> 'cancelled' AND array_position(steps, NEW.status) < array_position(steps, OLD.status) THEN
        RAISE EXCEPTION 'a lab test only moves forward' USING ERRCODE = 'P0001';
    END IF;
    IF OLD.sample_id IS NOT NULL AND NEW.sample_id IS DISTINCT FROM OLD.sample_id THEN
        RAISE EXCEPTION 'a test''s sample can''t change' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER rules BEFORE UPDATE OR DELETE ON lab_order_items FOR EACH ROW EXECUTE FUNCTION lab_item_rules();

CREATE FUNCTION lab_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'lab orders and samples never change' USING ERRCODE = 'P0001';
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON lab_orders FOR EACH ROW EXECUTE FUNCTION lab_is_final();
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON lab_samples FOR EACH ROW EXECUTE FUNCTION lab_is_final();

ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill', 'lab'));

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['lab_tests', 'lab_sequences', 'lab_orders', 'lab_samples', 'lab_order_items'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hms_app', t);
    END LOOP;
END $$;
