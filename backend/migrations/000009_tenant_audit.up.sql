-- The hospitals' audit log: like the platform's (000003), with one hash chain per hospital.
CREATE TABLE tenant_audit_log (
    tenant_id   uuid NOT NULL REFERENCES tenants,
    seq         bigint NOT NULL,
    at          timestamptz NOT NULL,
    user_id     uuid,
    action      text NOT NULL,
    target_type text NOT NULL,
    target_id   text NOT NULL,
    ip          text NOT NULL,
    user_agent  text NOT NULL,
    details     jsonb NOT NULL,
    hash        bytea NOT NULL,
    PRIMARY KEY (tenant_id, seq, at)
) PARTITION BY RANGE (at);
CREATE INDEX ON tenant_audit_log (tenant_id, user_id, action);
CREATE TABLE tenant_audit_log_default PARTITION OF tenant_audit_log DEFAULT;

CREATE TABLE tenant_audit_head (
    tenant_id uuid PRIMARY KEY REFERENCES tenants,
    seq       bigint NOT NULL,
    hash      bytea NOT NULL
);

CREATE FUNCTION tenant_audit_partitions(months integer) RETURNS integer LANGUAGE plpgsql
    SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    start_at timestamp := date_trunc('month', now() AT TIME ZONE 'UTC');
    m        timestamp;
BEGIN
    FOR i IN 0..months LOOP
        m := start_at + make_interval(months => i);
        EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF tenant_audit_log FOR VALUES FROM (%L) TO (%L)',
            'tenant_audit_log_' || to_char(m, 'YYYY_MM'),
            m AT TIME ZONE 'UTC', (m + interval '1 month') AT TIME ZONE 'UTC');
    END LOOP;
    RETURN months + 1;
END $$;
REVOKE EXECUTE ON FUNCTION tenant_audit_partitions(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION tenant_audit_partitions(integer) TO hms_admin;
SELECT tenant_audit_partitions(3);

CREATE TRIGGER insert_only BEFORE UPDATE OR DELETE ON tenant_audit_log
    FOR EACH ROW EXECUTE FUNCTION platform_audit_insert_only();
CREATE TRIGGER no_truncate BEFORE TRUNCATE ON tenant_audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION platform_audit_insert_only();

ALTER TABLE tenant_audit_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_audit_log FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_audit_log USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

ALTER TABLE tenant_audit_head ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_audit_head FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_audit_head USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

REVOKE UPDATE, DELETE ON tenant_audit_log, tenant_audit_log_default FROM hms_admin;
REVOKE DELETE ON tenant_audit_head FROM hms_admin;
GRANT SELECT, INSERT ON tenant_audit_log TO hms_app;
GRANT SELECT, INSERT, UPDATE ON tenant_audit_head TO hms_app;
