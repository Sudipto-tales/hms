-- Step 24b: daily totals for analytics, so a year's report never reads a year of bills.
-- Rebuilt from the ledgers by a nightly job; no patient is named here.
CREATE TABLE report_days (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    branch_id uuid NOT NULL,
    day       date NOT NULL,
    kind      text NOT NULL CHECK (kind IN ('billed', 'credited', 'sold', 'returned', 'taken', 'department', 'service', 'doctor_paid', 'doctor_seen', 'visits')),
    key       text NOT NULL DEFAULT '' CHECK (char_length(key) <= 200),
    paise     bigint NOT NULL,
    count     bigint NOT NULL,
    PRIMARY KEY (tenant_id, branch_id, day, kind, key),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

-- Days up to and including built_to are in report_days; later ones are read from the ledgers.
CREATE TABLE report_state (
    tenant_id uuid PRIMARY KEY REFERENCES tenants(id),
    built_to  date NOT NULL,
    built_at  timestamptz NOT NULL
);

CREATE INDEX credit_notes_day ON credit_notes (tenant_id, branch_id, day);
CREATE INDEX pharmacy_sales_branch ON pharmacy_sales (tenant_id, sold_at);
CREATE INDEX pharmacy_payments_at ON pharmacy_payments (tenant_id, at);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['report_days', 'report_state'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hms_app', t);
    END LOOP;
END $$;
