-- Hospital settings (step 12a). Every table is the hospital's own: tenant_id, forced RLS, one policy.
CREATE TABLE settings_profile (
    tenant_id  uuid PRIMARY KEY REFERENCES tenants,
    legal_name text NOT NULL DEFAULT '' CHECK (char_length(legal_name) <= 150),
    reg_no     text NOT NULL DEFAULT '' CHECK (char_length(reg_no) <= 60),
    phone      text NOT NULL DEFAULT '' CHECK (char_length(phone) <= 20),
    email      text NOT NULL DEFAULT '' CHECK (char_length(email) <= 254),
    address    text NOT NULL DEFAULT '' CHECK (char_length(address) <= 300), -- printed on bills; the billing address stays in tenants
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Branches belong to the tenant module; it gains an area and the main branch.
ALTER TABLE branches ADD COLUMN area text NOT NULL DEFAULT '' CHECK (char_length(area) <= 100);
ALTER TABLE branches ADD COLUMN main boolean NOT NULL DEFAULT false;
UPDATE branches b SET main = true
WHERE b.id = (SELECT x.id FROM branches x WHERE x.tenant_id = b.tenant_id ORDER BY x.created_at, x.id LIMIT 1);
CREATE UNIQUE INDEX one_main_branch ON branches (tenant_id) WHERE main;

CREATE TABLE settings_tax_rules (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants,
    service   text NOT NULL CHECK (char_length(service) BETWEEN 1 AND 80),
    code      text NOT NULL DEFAULT '' CHECK (code ~ '^[0-9]{0,8}$'), -- HSN or SAC
    exempt    boolean NOT NULL,
    rate_bp   integer NOT NULL CHECK (rate_bp BETWEEN 0 AND 4000), -- basis points: 500 is 5%
    position  integer NOT NULL,
    CHECK (NOT exempt OR rate_bp = 0),
    UNIQUE (tenant_id, service)
);

CREATE TABLE settings_billing (
    tenant_id      uuid PRIMARY KEY REFERENCES tenants,
    invoice_prefix text NOT NULL DEFAULT 'INV-' CHECK (invoice_prefix ~ '^[A-Z0-9/-]{1,10}$'),
    rounding       text NOT NULL DEFAULT 'rupee' CHECK (rounding IN ('rupee', 'none')),
    fy_start       smallint NOT NULL DEFAULT 4 CHECK (fy_start IN (1, 4)),
    tax_reviewed_at timestamptz -- the admin saved the tax list: the checklist ticks
);

CREATE TABLE settings_hours (
    tenant_id uuid NOT NULL REFERENCES tenants,
    branch_id uuid NOT NULL,
    service   text NOT NULL CHECK (service IN ('opd', 'lab', 'pharmacy')),
    opens     time NOT NULL,
    closes    time NOT NULL CHECK (closes > opens),
    PRIMARY KEY (tenant_id, branch_id, service),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

CREATE TABLE settings_holidays (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants,
    branch_id uuid NOT NULL,
    name      text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    day       date NOT NULL,
    UNIQUE (tenant_id, branch_id, day),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

CREATE TABLE settings_security (
    tenant_id          uuid PRIMARY KEY REFERENCES tenants,
    idle_minutes       smallint NOT NULL DEFAULT 30 CHECK (idle_minutes BETWEEN 5 AND 30),
    staff_second_check boolean NOT NULL DEFAULT false, -- admins always have it
    support_access     text NOT NULL DEFAULT 'approval' CHECK (support_access IN ('approval', 'never')),
    updated_at         timestamptz NOT NULL DEFAULT now()
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['settings_profile', 'settings_tax_rules', 'settings_billing', 'settings_hours', 'settings_holidays', 'settings_security'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hms_app', t);
    END LOOP;
END $$;
