CREATE TABLE platform_users (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name           text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    email          citext NOT NULL UNIQUE CHECK (char_length(email::text) BETWEEN 3 AND 254),
    role           text NOT NULL CHECK (role IN ('owner', 'finance', 'support', 'viewer', 'developer')),
    status         text NOT NULL DEFAULT 'invited' CHECK (status IN ('invited', 'active', 'disabled')),
    password_hash  text,
    mfa_secret     bytea,
    mfa_key_id     text,
    mfa_enabled_at timestamptz,
    mfa_last_step  bigint NOT NULL DEFAULT 0,
    failed_count   integer NOT NULL DEFAULT 0,
    lock_count     integer NOT NULL DEFAULT 0,
    locked_until   timestamptz,
    last_login_at  timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT active_needs_password_and_mfa CHECK (
        status <> 'active' OR (password_hash IS NOT NULL AND mfa_secret IS NOT NULL
            AND mfa_key_id IS NOT NULL AND mfa_enabled_at IS NOT NULL))
);

CREATE TABLE platform_recovery_codes (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id   uuid NOT NULL REFERENCES platform_users ON DELETE CASCADE,
    code_hash bytea NOT NULL,
    used_at   timestamptz,
    UNIQUE (user_id, code_hash)
);

CREATE TABLE platform_invites (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES platform_users ON DELETE CASCADE,
    token_hash  bytea NOT NULL UNIQUE,
    invited_by  uuid REFERENCES platform_users,
    expires_at  timestamptz NOT NULL,
    accepted_at timestamptz,
    revoked_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON platform_invites (user_id);
CREATE INDEX ON platform_invites (invited_by);
