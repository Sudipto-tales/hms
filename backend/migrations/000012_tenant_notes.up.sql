-- The HMS team's own notes on a hospital. No rights for hms_app: the hospital never sees them.
CREATE TABLE tenant_notes (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants,
    text      text NOT NULL CHECK (char_length(text) BETWEEN 1 AND 1000),
    by_user   uuid NOT NULL,
    by_name   text NOT NULL, -- as it was then
    at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON tenant_notes (tenant_id, at DESC);
ALTER TABLE tenant_notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_notes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_notes USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
