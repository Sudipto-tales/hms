-- Every employee is a users row; status 'none' is someone without a login (ward staff, housekeeping).
ALTER TABLE users DROP CONSTRAINT users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check CHECK (status IN ('none', 'invited', 'active', 'disabled'));
-- No email is '': many ward staff have none. Only real addresses must differ.
ALTER TABLE users DROP CONSTRAINT users_email_check;
ALTER TABLE users ADD CONSTRAINT users_email_check CHECK (email = '' OR char_length(email::text) BETWEEN 3 AND 254);
ALTER TABLE users DROP CONSTRAINT users_tenant_id_email_key;
CREATE UNIQUE INDEX users_email ON users (tenant_id, email) WHERE email <> '';
ALTER TABLE users
    ADD COLUMN code text, -- EMP-0001
    ADD COLUMN seq integer,
    ADD COLUMN username citext CHECK (username ~ '^[a-z0-9._-]{3,40}$'),
    ADD COLUMN job_type text NOT NULL DEFAULT 'administration'
        CHECK (job_type IN ('doctor', 'nurse', 'hr', 'receptionist', 'accountant', 'pharmacist', 'lab_tech', 'administration', 'support')),
    ADD COLUMN department_id uuid,
    ADD COLUMN branch_id uuid,
    ADD COLUMN gender text CHECK (gender IN ('female', 'male', 'other')),
    ADD COLUMN joined_on date,
    ADD COLUMN employed boolean NOT NULL DEFAULT true,
    ADD COLUMN must_change_password boolean NOT NULL DEFAULT false,
    ADD COLUMN password_changed_at timestamptz,
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now(),
    ADD CONSTRAINT users_username UNIQUE (tenant_id, username),
    ADD CONSTRAINT users_seq UNIQUE (tenant_id, seq),
    ADD CONSTRAINT login_needs_name CHECK (status = 'none' OR email <> '' OR username IS NOT NULL),
    ADD FOREIGN KEY (tenant_id, department_id) REFERENCES departments (tenant_id, id),
    ADD FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id);

UPDATE users u SET seq = n.seq, code = 'EMP-' || lpad(n.seq::text, 4, '0'), password_changed_at = CASE WHEN u.password_hash IS NOT NULL THEN u.created_at END
FROM (SELECT id, row_number() OVER (PARTITION BY tenant_id ORDER BY created_at, id)::integer AS seq FROM users) n
WHERE n.id = u.id;
ALTER TABLE users ALTER COLUMN seq SET NOT NULL, ALTER COLUMN code SET NOT NULL;

-- Employee numbers have no gaps worth caring about, but two at once must not collide.
CREATE FUNCTION users_number() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.seq IS NULL THEN
        PERFORM pg_advisory_xact_lock(hashtext('users_seq:' || NEW.tenant_id::text));
        SELECT coalesce(max(seq), 0) + 1 INTO NEW.seq FROM users WHERE tenant_id = NEW.tenant_id;
    END IF;
    NEW.code := 'EMP-' || lpad(NEW.seq::text, 4, '0');
    RETURN NEW;
END $$;
CREATE TRIGGER users_number BEFORE INSERT ON users FOR EACH ROW EXECUTE FUNCTION users_number();

ALTER TABLE roles ADD COLUMN description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 200);
ALTER TABLE roles ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now();

CREATE TABLE role_permissions (
    tenant_id uuid NOT NULL REFERENCES tenants,
    role_id   uuid NOT NULL,
    perm      text NOT NULL CHECK (perm ~ '^[a-z_]+:[a-z_]+$'),
    PRIMARY KEY (tenant_id, role_id, perm),
    FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id) ON DELETE CASCADE
);
ALTER TABLE role_permissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE role_permissions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON role_permissions USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT, INSERT, DELETE ON role_permissions TO hms_app;
CREATE INDEX ON user_roles (tenant_id, role_id);
