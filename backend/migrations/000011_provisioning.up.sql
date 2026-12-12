ALTER TABLE tenants
    ADD COLUMN city    text CHECK (char_length(city) BETWEEN 1 AND 100),
    ADD COLUMN address text CHECK (char_length(address) BETWEEN 1 AND 300);

ALTER TABLE users ADD COLUMN phone text CHECK (phone ~ '^\+91[6-9][0-9]{9}$');

-- Chosen in the wizard. Step 08 bills by them.
ALTER TABLE tenant_plans
    ADD COLUMN cycle         text CHECK (cycle IN ('monthly', 'yearly')),
    ADD COLUMN trial_ends_at timestamptz;

-- What a new hospital starts with. The highest version is used.
CREATE TABLE seed_templates (
    category text NOT NULL REFERENCES categories,
    version  integer NOT NULL CHECK (version > 0),
    content  jsonb NOT NULL,
    PRIMARY KEY (category, version)
);
INSERT INTO seed_templates (category, version, content) VALUES ('hospital', 1, '{"departments": [
    "General Medicine", "Pediatrics", "Orthopedics", "Gynecology", "Cardiology", "Dermatology", "ENT", "Nursing",
    "Laboratory", "Pharmacy", "Front Office", "Accounts", "Human Resources", "Administration"]}');

CREATE TABLE provisioning_runs (
    tenant_id  uuid PRIMARY KEY REFERENCES tenants,
    status     text NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'failed', 'done')),
    done       text[] NOT NULL DEFAULT '{}', -- finished steps
    input      jsonb NOT NULL,               -- what the wizard was given; emptied at the end
    error      text NOT NULL DEFAULT '',
    by_user    uuid NOT NULL,
    by_name    text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE provisioning_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE provisioning_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON provisioning_runs USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
