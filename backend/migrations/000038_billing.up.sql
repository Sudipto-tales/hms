-- Step 17a: charges and bills. Money is whole paise; a bill is a frozen snapshot of its lines.

-- Everything billable. A source event (a completed visit) adds one row however often it's sent.
CREATE TABLE charges (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants,
    branch_id     uuid NOT NULL,
    patient_id    uuid NOT NULL,
    source        text NOT NULL CHECK (source IN ('consultation', 'tariff')),
    source_ref    uuid NOT NULL, -- the appointment, or a client key for a manual line
    visit_id      uuid,          -- the appointment it belongs to, for grouping and the diagnosis
    department_id uuid,
    doctor_id     uuid,
    tariff_id     uuid,
    description   text NOT NULL CHECK (char_length(description) BETWEEN 1 AND 160),
    code          text NOT NULL DEFAULT '' CHECK (code ~ '^[0-9]{0,8}$'), -- HSN or SAC
    qty           integer NOT NULL CHECK (qty BETWEEN 1 AND 999),
    rate_paise    bigint NOT NULL CHECK (rate_paise BETWEEN 0 AND 100000000),
    exempt        boolean NOT NULL,
    tax_bp        integer NOT NULL CHECK (tax_bp BETWEEN 0 AND 4000),
    status        text NOT NULL DEFAULT 'unbilled' CHECK (status IN ('unbilled', 'billed', 'cancelled')),
    cancel_reason text NOT NULL DEFAULT '' CHECK (char_length(cancel_reason) <= 200),
    cancelled_by  uuid,
    cancelled_at  timestamptz,
    visit_at      timestamptz NOT NULL, -- when the service was given
    added_by      uuid,          -- nil: posted by the system
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK (NOT exempt OR tax_bp = 0),
    CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL)),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, source, source_ref),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id)
);
CREATE INDEX charges_patient ON charges (tenant_id, patient_id, created_at);
CREATE INDEX charges_open ON charges (tenant_id, branch_id) WHERE status = 'unbilled';

-- Bill numbers per branch per financial year, without gaps: the row is locked while a bill is issued.
CREATE TABLE bill_sequences (
    tenant_id uuid NOT NULL REFERENCES tenants,
    branch_id uuid NOT NULL,
    fy        smallint NOT NULL, -- the year it starts in, e.g. 2026 for 2026-27
    last      integer NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, branch_id, fy),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

CREATE TABLE bills (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants,
    branch_id      uuid NOT NULL,
    patient_id     uuid NOT NULL,
    number         text NOT NULL,
    fy             smallint NOT NULL,
    seq            integer NOT NULL,
    title          text NOT NULL CHECK (title IN ('tax_invoice', 'bill_of_supply', 'both')),
    subtotal_paise bigint NOT NULL CHECK (subtotal_paise >= 0),
    discount_paise bigint NOT NULL CHECK (discount_paise >= 0),
    tax_paise      bigint NOT NULL CHECK (tax_paise >= 0),
    igst           boolean NOT NULL,
    round_paise    integer NOT NULL CHECK (round_paise BETWEEN -50 AND 50),
    total_paise    bigint NOT NULL CHECK (total_paise >= 0),
    discount_note  text NOT NULL DEFAULT '' CHECK (char_length(discount_note) <= 200),
    header         jsonb NOT NULL, -- hospital, branch and patient as printed that day
    choices        jsonb NOT NULL, -- what the biller chose to print
    template       text NOT NULL CHECK (template IN ('classic', 'minimal', 'modern')),
    diagnosis      text NOT NULL DEFAULT '' CHECK (char_length(diagnosis) <= 300),
    client_key     uuid NOT NULL,
    issued_by      uuid NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, client_key),
    UNIQUE (tenant_id, branch_id, fy, seq),
    UNIQUE (tenant_id, number),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id)
);
CREATE INDEX bills_branch ON bills (tenant_id, branch_id, created_at);
CREATE INDEX bills_patient ON bills (tenant_id, patient_id);

CREATE TABLE bill_lines (
    tenant_id      uuid NOT NULL REFERENCES tenants,
    bill_id        uuid NOT NULL,
    position       smallint NOT NULL,
    charge_id      uuid NOT NULL,
    description    text NOT NULL,
    code           text NOT NULL,
    qty            integer NOT NULL,
    rate_paise     bigint NOT NULL,
    discount_paise bigint NOT NULL CHECK (discount_paise >= 0),
    exempt         boolean NOT NULL,
    tax_bp         integer NOT NULL,
    tax_paise      bigint NOT NULL CHECK (tax_paise >= 0),
    amount_paise   bigint NOT NULL CHECK (amount_paise >= 0), -- qty × rate − discount, before tax
    day            date NOT NULL,
    department     text NOT NULL DEFAULT '',
    doctor         text NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, bill_id, position),
    -- One charge, one bill. A credit note (17b) will release it by moving it to a new row of its own.
    UNIQUE (tenant_id, charge_id),
    FOREIGN KEY (tenant_id, bill_id) REFERENCES bills (tenant_id, id),
    FOREIGN KEY (tenant_id, charge_id) REFERENCES charges (tenant_id, id)
);

-- Saved print choices ("OPD short", "Insurance full"); one may be the hospital's default.
CREATE TABLE print_presets (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    choices    jsonb NOT NULL,
    template   text NOT NULL CHECK (template IN ('classic', 'minimal', 'modern')),
    is_default boolean NOT NULL DEFAULT false,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);
CREATE UNIQUE INDEX one_default_preset ON print_presets (tenant_id) WHERE is_default;

-- An issued bill never changes; a charge on a bill can't be cancelled or repriced.
CREATE FUNCTION bill_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'an issued bill can''t change' USING ERRCODE = 'P0001';
END $$;
CREATE TRIGGER bill_is_final BEFORE UPDATE OR DELETE ON bills FOR EACH ROW EXECUTE FUNCTION bill_is_final();
CREATE TRIGGER bill_line_is_final BEFORE UPDATE OR DELETE ON bill_lines FOR EACH ROW EXECUTE FUNCTION bill_is_final();

CREATE FUNCTION charge_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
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
CREATE TRIGGER charge_rules BEFORE UPDATE OR DELETE ON charges FOR EACH ROW EXECUTE FUNCTION charge_rules();

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['charges', 'bill_sequences', 'bills', 'bill_lines', 'print_presets'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
    END LOOP;
END $$;
GRANT SELECT, INSERT, UPDATE ON charges, bill_sequences TO hms_app;
GRANT SELECT, INSERT ON bills, bill_lines TO hms_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON print_presets TO hms_app;
