CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants,
    name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    email         citext NOT NULL CHECK (char_length(email::text) BETWEEN 3 AND 254),
    status        text NOT NULL DEFAULT 'invited' CHECK (status IN ('invited', 'active', 'disabled')),
    password_hash text,
    question      text, -- the security question's key
    answer_hash   text,
    failed_count  integer NOT NULL DEFAULT 0,
    lock_count    integer NOT NULL DEFAULT 0,
    locked_until  timestamptz,
    last_login_at timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, email),
    CONSTRAINT active_needs_password CHECK (status <> 'active' OR password_hash IS NOT NULL),
    CONSTRAINT question_needs_answer CHECK ((question IS NULL) = (answer_hash IS NULL))
);

CREATE TABLE roles (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    system_key text, -- 'admin' may do everything; null: the hospital's own role
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, name),
    UNIQUE (tenant_id, system_key)
);

CREATE TABLE user_roles (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants,
    user_id   uuid NOT NULL,
    role_id   uuid NOT NULL,
    branch_id uuid, -- null: every branch
    UNIQUE NULLS NOT DISTINCT (tenant_id, user_id, role_id, branch_id),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

CREATE TABLE user_invites (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants,
    user_id     uuid NOT NULL,
    token_hash  bytea NOT NULL UNIQUE,
    expires_at  timestamptz NOT NULL,
    accepted_at timestamptz,
    revoked_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);
CREATE INDEX ON user_invites (tenant_id, user_id);

-- Browsers that passed the admin's second check.
CREATE TABLE trusted_devices (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants,
    user_id    uuid NOT NULL,
    token_hash bytea NOT NULL,
    user_agent text NOT NULL,
    ip         text NOT NULL,
    expires_at timestamptz NOT NULL,
    UNIQUE (tenant_id, user_id, token_hash),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);

CREATE TABLE terms_acceptances (
    tenant_id uuid NOT NULL REFERENCES tenants,
    user_id   uuid NOT NULL,
    version   text NOT NULL,
    ip        text NOT NULL,
    at        timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, user_id, version),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['users', 'roles', 'user_roles', 'user_invites', 'trusted_devices', 'terms_acceptances'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
    END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE ON users, user_invites TO hms_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON roles, user_roles, trusted_devices TO hms_app;
GRANT SELECT, INSERT ON terms_acceptances TO hms_app;
