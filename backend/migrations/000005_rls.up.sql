-- hms_app: hospital requests; row-level security always applies.
-- hms_admin: the console and platform jobs; sees every hospital.
-- Both get their sign-in password outside migrations, so none is stored here.
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'hms_app') THEN CREATE ROLE hms_app; END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'hms_admin') THEN CREATE ROLE hms_admin; END IF;
END $$;
ALTER ROLE hms_app NOBYPASSRLS;
ALTER ROLE hms_admin BYPASSRLS;

GRANT USAGE ON SCHEMA public TO hms_app, hms_admin;

-- Every new table has to grant hms_app what it needs; hms_admin gets it by default.
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO hms_admin;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO hms_admin;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE ON SEQUENCES TO hms_admin;
REVOKE UPDATE, DELETE ON platform_audit_log, platform_audit_log_default, tenant_status_events FROM hms_admin;
DO $$ BEGIN
    IF to_regclass('public.schema_migrations') IS NOT NULL THEN
        REVOKE ALL ON schema_migrations FROM hms_admin;
    END IF;
END $$;

-- Creating a partition needs the table's owner.
ALTER FUNCTION platform_audit_partitions(integer) SECURITY DEFINER SET search_path = public, pg_temp;
REVOKE EXECUTE ON FUNCTION platform_audit_partitions(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform_audit_partitions(integer) TO hms_admin;

-- NULL when no hospital is set, and NULL matches no row.
CREATE FUNCTION current_tenant_id() RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT NULLIF(current_setting('app.tenant_id', true), '')::uuid
$$;

ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenants USING (id = current_tenant_id()) WITH CHECK (id = current_tenant_id());

ALTER TABLE branches ENABLE ROW LEVEL SECURITY;
ALTER TABLE branches FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON branches USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

ALTER TABLE departments ENABLE ROW LEVEL SECURITY;
ALTER TABLE departments FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON departments USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

ALTER TABLE tenant_status_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_status_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_status_events USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT ON tenants, categories TO hms_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON branches, departments TO hms_app;
