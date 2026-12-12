-- One gap-free series per prefix and financial year (GST rule 46).
CREATE TABLE invoice_sequences (
    prefix text NOT NULL,
    fy     text NOT NULL CHECK (fy ~ '^[0-9]{2}-[0-9]{2}$'),
    last   integer NOT NULL CHECK (last > 0),
    PRIMARY KEY (prefix, fy)
);

CREATE TABLE platform_invoices (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       uuid NOT NULL REFERENCES tenants,
    number          text NOT NULL UNIQUE,
    issued_at       timestamptz NOT NULL,
    due_at          timestamptz NOT NULL,
    period_start    date NOT NULL,
    period_end      date NOT NULL CHECK (period_end >= period_start),
    seller          jsonb NOT NULL, -- as they were when issued
    buyer           jsonb NOT NULL,
    place_of_supply text NOT NULL,
    taxable_paise   bigint NOT NULL CHECK (taxable_paise > 0),
    cgst_paise      bigint NOT NULL CHECK (cgst_paise >= 0),
    sgst_paise      bigint NOT NULL CHECK (sgst_paise >= 0),
    igst_paise      bigint NOT NULL CHECK (igst_paise >= 0),
    round_off_paise bigint NOT NULL CHECK (round_off_paise BETWEEN -50 AND 50),
    total_paise     bigint NOT NULL,
    paid_paise      bigint NOT NULL DEFAULT 0 CHECK (paid_paise >= 0),
    status          text NOT NULL DEFAULT 'issued' CHECK (status IN ('issued', 'partially_paid', 'paid', 'cancelled')),
    pdf_key         text,
    by_user         uuid, -- NULL: the daily run
    by_name         text NOT NULL,
    UNIQUE (tenant_id, id),
    CONSTRAINT adds_up CHECK (total_paise = taxable_paise + cgst_paise + sgst_paise + igst_paise + round_off_paise),
    CONSTRAINT one_tax CHECK (igst_paise = 0 OR (cgst_paise = 0 AND sgst_paise = 0))
);
CREATE UNIQUE INDEX one_invoice_a_period ON platform_invoices (tenant_id, period_start) WHERE status <> 'cancelled';
CREATE INDEX ON platform_invoices (tenant_id, issued_at DESC);

CREATE TABLE platform_invoice_lines (
    tenant_id    uuid NOT NULL REFERENCES tenants,
    invoice_id   uuid NOT NULL,
    line         smallint NOT NULL CHECK (line > 0),
    description  text NOT NULL CHECK (char_length(description) BETWEEN 1 AND 200),
    sac          text NOT NULL CHECK (sac ~ '^[0-9]{6}$'),
    quantity     integer NOT NULL CHECK (quantity > 0),
    unit_paise   bigint NOT NULL CHECK (unit_paise >= 0),
    amount_paise bigint NOT NULL CHECK (amount_paise = unit_paise * quantity),
    PRIMARY KEY (invoice_id, line),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES platform_invoices (tenant_id, id)
);

-- An issued invoice is never edited: only its payment state moves, and its PDF is stored once.
CREATE FUNCTION platform_invoice_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'UPDATE' OR TG_TABLE_NAME = 'platform_invoice_lines' THEN
        RAISE EXCEPTION 'an issued invoice cannot change';
    END IF;
    IF (to_jsonb(NEW) - 'status' - 'paid_paise' - 'pdf_key') IS DISTINCT FROM (to_jsonb(OLD) - 'status' - 'paid_paise' - 'pdf_key')
        OR (OLD.pdf_key IS NOT NULL AND NEW.pdf_key IS DISTINCT FROM OLD.pdf_key) THEN
        RAISE EXCEPTION 'an issued invoice cannot change';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON platform_invoices FOR EACH ROW EXECUTE FUNCTION platform_invoice_is_final();
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON platform_invoice_lines FOR EACH ROW EXECUTE FUNCTION platform_invoice_is_final();
CREATE TRIGGER no_truncate BEFORE TRUNCATE ON platform_invoices FOR EACH STATEMENT EXECUTE FUNCTION platform_invoice_is_final();
CREATE TRIGGER no_truncate BEFORE TRUNCATE ON platform_invoice_lines FOR EACH STATEMENT EXECUTE FUNCTION platform_invoice_is_final();
REVOKE DELETE ON platform_invoices, platform_invoice_lines FROM hms_admin;
REVOKE UPDATE ON platform_invoice_lines FROM hms_admin;

ALTER TABLE platform_invoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform_invoices FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform_invoices USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
ALTER TABLE platform_invoice_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform_invoice_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON platform_invoice_lines USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT ON platform_invoices, platform_invoice_lines TO hms_app;
