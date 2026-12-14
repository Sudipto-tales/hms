-- Wards and beds of each branch (step 21a). Admissions (21) will set beds occupied.
CREATE TABLE wards (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants,
    branch_id  uuid NOT NULL,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    kind       text NOT NULL CHECK (kind IN ('general', 'semi_private', 'private', 'icu', 'hdu', 'nicu', 'picu', 'maternity', 'isolation', 'daycare')),
    floor      text NOT NULL DEFAULT '' CHECK (char_length(floor) <= 30),
    tariff_id  uuid, -- the price list row billed per bed-day
    active     boolean NOT NULL DEFAULT true,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, tariff_id) REFERENCES settings_tariffs (tenant_id, id)
);
CREATE UNIQUE INDEX wards_name ON wards (tenant_id, branch_id, lower(name));

CREATE TABLE beds (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants,
    branch_id    uuid NOT NULL,
    ward_id      uuid NOT NULL,
    code         text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{0,11}$'),
    status       text NOT NULL DEFAULT 'available' CHECK (status IN ('available', 'occupied', 'cleaning', 'blocked')),
    block_reason text NOT NULL DEFAULT '' CHECK (char_length(block_reason) <= 120),
    active       boolean NOT NULL DEFAULT true,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, branch_id, code),
    CHECK (status = 'blocked' OR block_reason = ''),
    CHECK (active OR status <> 'occupied'),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, ward_id) REFERENCES wards (tenant_id, id)
);
CREATE INDEX ON beds (tenant_id, ward_id);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['wards', 'beds'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hms_app', t);
    END LOOP;
END $$;
