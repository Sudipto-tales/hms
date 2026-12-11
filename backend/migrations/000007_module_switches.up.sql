CREATE TABLE tenant_plans (
    tenant_id       uuid PRIMARY KEY REFERENCES tenants,
    plan_version_id uuid NOT NULL REFERENCES plan_versions,
    changed_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON tenant_plans (plan_version_id);

-- One hospital's differences from its plan.
CREATE TABLE tenant_module_overrides (
    tenant_id  uuid NOT NULL REFERENCES tenants,
    module_key text NOT NULL,
    enabled    boolean NOT NULL,
    billed     boolean NOT NULL,
    reason     text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200),
    by_name    text NOT NULL, -- as it was then
    at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, module_key),
    CONSTRAINT only_extras_are_billed CHECK (enabled OR NOT billed)
);

-- The kill switch (Doc 14 §2): for everyone, and for one hospital.
CREATE TABLE module_pauses (
    module_key text PRIMARY KEY,
    reason     text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200),
    by_name    text NOT NULL,
    at         timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE tenant_module_pauses (
    tenant_id  uuid NOT NULL REFERENCES tenants,
    module_key text NOT NULL,
    reason     text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200),
    by_name    text NOT NULL,
    at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, module_key)
);

-- No grants to hms_app: the API reads these for a hospital, its pages never do.
ALTER TABLE tenant_plans ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_plans FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_plans USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

ALTER TABLE tenant_module_overrides ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_module_overrides FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_module_overrides USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

ALTER TABLE tenant_module_pauses ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_module_pauses FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_module_pauses USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
