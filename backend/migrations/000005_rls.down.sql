DROP POLICY tenant_isolation ON tenant_status_events;
DROP POLICY tenant_isolation ON departments;
DROP POLICY tenant_isolation ON branches;
DROP POLICY tenant_isolation ON tenants;
ALTER TABLE tenant_status_events NO FORCE ROW LEVEL SECURITY, DISABLE ROW LEVEL SECURITY;
ALTER TABLE departments NO FORCE ROW LEVEL SECURITY, DISABLE ROW LEVEL SECURITY;
ALTER TABLE branches NO FORCE ROW LEVEL SECURITY, DISABLE ROW LEVEL SECURITY;
ALTER TABLE tenants NO FORCE ROW LEVEL SECURITY, DISABLE ROW LEVEL SECURITY;
DROP FUNCTION current_tenant_id();
ALTER FUNCTION platform_audit_partitions(integer) SECURITY INVOKER RESET search_path;
GRANT EXECUTE ON FUNCTION platform_audit_partitions(integer) TO PUBLIC;
-- Takes back every right in this database. The roles stay: they belong to the whole server.
DROP OWNED BY hms_app, hms_admin;
