-- Step 17b: the money ledger at the counter. Rows are only ever added: a refund is its own row.

-- A credited bill's charges come back as new unbilled rows pointing at the old ones.
ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill'));

-- Receipt, refund and credit-note numbers per branch per financial year, without gaps.
CREATE TABLE doc_sequences (
    tenant_id uuid NOT NULL REFERENCES tenants,
    branch_id uuid NOT NULL,
    kind      text NOT NULL CHECK (kind IN ('receipt', 'refund', 'credit')),
    fy        smallint NOT NULL,
    last      integer NOT NULL DEFAULT 0,
    PRIMARY KEY (tenant_id, branch_id, kind, fy),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

CREATE TABLE payments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants,
    branch_id    uuid NOT NULL,
    bill_id      uuid NOT NULL,
    patient_id   uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('payment', 'refund')),
    method       text NOT NULL CHECK (method IN ('cash', 'upi', 'card', 'other')),
    amount_paise bigint NOT NULL CHECK (amount_paise BETWEEN 1 AND 1000000000),
    reference    text NOT NULL DEFAULT '' CHECK (char_length(reference) <= 60),
    reason       text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
    number       text NOT NULL,
    day          date NOT NULL, -- the branch's business day (IST)
    client_key   uuid NOT NULL,
    created_by   uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (kind = 'payment' OR reason <> ''),
    UNIQUE (tenant_id, client_key),
    UNIQUE (tenant_id, number),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, bill_id) REFERENCES bills (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id)
);
CREATE INDEX payments_bill ON payments (tenant_id, bill_id);
CREATE INDEX payments_day ON payments (tenant_id, branch_id, day);

CREATE TABLE credit_notes (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants,
    branch_id  uuid NOT NULL,
    bill_id    uuid NOT NULL,
    number     text NOT NULL,
    reason     text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200),
    day        date NOT NULL,
    client_key uuid NOT NULL,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, bill_id), -- a bill is credited once, in full
    UNIQUE (tenant_id, client_key),
    UNIQUE (tenant_id, number),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, bill_id) REFERENCES bills (tenant_id, id)
);

CREATE TABLE day_closures (
    tenant_id uuid NOT NULL REFERENCES tenants,
    branch_id uuid NOT NULL,
    day       date NOT NULL,
    totals    jsonb NOT NULL, -- the report as it stood at closing
    cash_counted_paise bigint CHECK (cash_counted_paise >= 0),
    note      text NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    closed_by uuid NOT NULL,
    closed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, branch_id, day),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

CREATE TRIGGER payment_is_final BEFORE UPDATE OR DELETE ON payments FOR EACH ROW EXECUTE FUNCTION bill_is_final();
CREATE TRIGGER credit_is_final BEFORE UPDATE OR DELETE ON credit_notes FOR EACH ROW EXECUTE FUNCTION bill_is_final();
CREATE TRIGGER closure_is_final BEFORE UPDATE OR DELETE ON day_closures FOR EACH ROW EXECUTE FUNCTION bill_is_final();

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['doc_sequences', 'payments', 'credit_notes', 'day_closures'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
    END LOOP;
END $$;
GRANT SELECT, INSERT, UPDATE ON doc_sequences TO hms_app;
GRANT SELECT, INSERT ON payments, credit_notes, day_closures TO hms_app;
