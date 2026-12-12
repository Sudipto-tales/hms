-- Step 12b. Departments belong to the tenant module; they gain what the demo's form asks for.
ALTER TABLE departments ADD COLUMN location text NOT NULL DEFAULT '' CHECK (char_length(location) <= 100);
ALTER TABLE departments ADD COLUMN clinical boolean NOT NULL DEFAULT true;
-- A hospital account; checked through hospitalauth, so no key into its table.
ALTER TABLE departments ADD COLUMN head_user_id uuid;

-- Tariffs point at tax rules, so those keep their ids from now on.
ALTER TABLE settings_tax_rules ADD CONSTRAINT tax_rule_tenant UNIQUE (tenant_id, id);

-- The price list (Doc 02 ServiceCatalog). Bills (step 17) copy price and tax onto each line.
CREATE TABLE settings_tariffs (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants,
    code          text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9-]{0,19}$'),
    name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    department_id uuid,
    tax_rule_id   uuid NOT NULL,
    price_paise   bigint NOT NULL CHECK (price_paise BETWEEN 0 AND 100000000), -- up to ₹10 lakh
    active        boolean NOT NULL DEFAULT true,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, code),
    FOREIGN KEY (tenant_id, department_id) REFERENCES departments (tenant_id, id),
    FOREIGN KEY (tenant_id, tax_rule_id) REFERENCES settings_tax_rules (tenant_id, id)
);

-- A branch's own price; none: the tariff's price.
CREATE TABLE settings_tariff_prices (
    tenant_id   uuid NOT NULL REFERENCES tenants,
    tariff_id   uuid NOT NULL,
    branch_id   uuid NOT NULL,
    price_paise bigint NOT NULL CHECK (price_paise BETWEEN 0 AND 100000000),
    PRIMARY KEY (tenant_id, tariff_id, branch_id),
    FOREIGN KEY (tenant_id, tariff_id) REFERENCES settings_tariffs (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['settings_tariffs', 'settings_tariff_prices'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hms_app', t);
    END LOOP;
END $$;
