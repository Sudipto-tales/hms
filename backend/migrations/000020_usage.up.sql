-- Feature use per hospital, module and day (Doc 14 §5). Counts only, never what was done.
CREATE TABLE usage_daily (
    tenant_id uuid NOT NULL REFERENCES tenants,
    day       date NOT NULL,
    module    text NOT NULL CHECK (char_length(module) BETWEEN 1 AND 50),
    actions   bigint NOT NULL CHECK (actions >= 0),
    last_at   timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, day, module)
);

-- What a hospital held at the end of a day: files exactly, the database as an estimate.
CREATE TABLE usage_snapshots (
    tenant_id   uuid NOT NULL REFERENCES tenants,
    day         date NOT NULL,
    files_bytes bigint NOT NULL CHECK (files_bytes >= 0),
    db_bytes    bigint NOT NULL CHECK (db_bytes >= 0),
    PRIMARY KEY (tenant_id, day)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['usage_daily', 'usage_snapshots'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
    END LOOP;
END $$;

-- Hospitals share tables, so their database size can only be estimated: each table's rows of the
-- hospital times that table's average row size (with TOAST and indexes).
CREATE FUNCTION tenant_db_estimate(t uuid) RETURNS bigint LANGUAGE plpgsql STABLE AS $$
DECLARE
    r record;
    mine bigint;
    every bigint;
    total numeric := 0;
BEGIN
    FOR r IN
        SELECT c.oid, c.relname FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = 'public'
        JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped
        WHERE c.relkind = 'r'
    LOOP
        EXECUTE format('SELECT count(*) FILTER (WHERE tenant_id = $1), count(*) FROM %I', r.relname) INTO mine, every USING t;
        IF mine > 0 THEN
            total := total + mine * (pg_total_relation_size(r.oid)::numeric / every);
        END IF;
    END LOOP;
    RETURN total::bigint;
END $$;
GRANT EXECUTE ON FUNCTION tenant_db_estimate(uuid) TO hms_admin;
