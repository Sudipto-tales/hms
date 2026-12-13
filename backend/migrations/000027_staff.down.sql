DROP TRIGGER users_number ON users;
DROP FUNCTION users_number();
DROP TABLE role_permissions;
DROP INDEX IF EXISTS user_roles_tenant_id_role_id_idx;
ALTER TABLE roles DROP COLUMN description, DROP COLUMN updated_at;
DELETE FROM user_roles ur USING users u WHERE u.id = ur.user_id AND u.status = 'none';
DELETE FROM users WHERE status = 'none';
ALTER TABLE users DROP CONSTRAINT login_needs_name, DROP CONSTRAINT users_username, DROP CONSTRAINT users_seq,
    DROP COLUMN code, DROP COLUMN seq, DROP COLUMN username, DROP COLUMN job_type, DROP COLUMN department_id,
    DROP COLUMN branch_id, DROP COLUMN gender, DROP COLUMN joined_on, DROP COLUMN employed,
    DROP COLUMN must_change_password, DROP COLUMN password_changed_at, DROP COLUMN updated_at;
DROP INDEX users_email;
ALTER TABLE users ADD CONSTRAINT users_tenant_id_email_key UNIQUE (tenant_id, email);
ALTER TABLE users DROP CONSTRAINT users_email_check;
ALTER TABLE users ADD CONSTRAINT users_email_check CHECK (char_length(email::text) BETWEEN 3 AND 254);
ALTER TABLE users DROP CONSTRAINT users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check CHECK (status IN ('invited', 'active', 'disabled'));
