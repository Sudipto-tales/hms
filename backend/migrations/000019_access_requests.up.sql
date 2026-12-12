-- Tenant Admin password reset, approved by the platform (Doc 06 §2). The window works only in the
-- browser that asked: browser_hash is the hash of a cookie only that browser holds.
CREATE TABLE access_requests (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         uuid NOT NULL REFERENCES tenants,
    user_id           uuid NOT NULL,
    status            text NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'approved', 'otp_sent', 'otp_ok', 'done', 'rejected', 'expired', 'replaced', 'failed')),
    browser_hash      bytea NOT NULL UNIQUE,
    attempt           integer NOT NULL CHECK (attempt >= 1), -- the account's request number that day
    ip                text NOT NULL,
    user_agent        text NOT NULL,
    requested_at      timestamptz NOT NULL,
    pending_until     timestamptz NOT NULL,
    decided_by        uuid,
    decided_by_name   text,
    decided_at        timestamptz,
    reason            text CHECK (char_length(reason) <= 300),
    window_expires_at timestamptz,
    otp_hash          bytea,
    otp_expires_at    timestamptz,
    otp_sent_at       timestamptz,
    otp_tries         integer NOT NULL DEFAULT 0,
    sum_answer        integer,
    finished_at       timestamptz,
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    CHECK ((status IN ('pending', 'replaced') OR (status = 'expired' AND decided_at IS NULL)) OR decided_at IS NOT NULL),
    CHECK (status NOT IN ('approved', 'otp_sent', 'otp_ok', 'done') OR window_expires_at IS NOT NULL)
);
CREATE INDEX ON access_requests (tenant_id, user_id, requested_at DESC);
CREATE INDEX ON access_requests (requested_at DESC);

-- Requests back off 5 → 10 → 20 min … per account, counted afresh each day in the hospital's time zone.
-- Keyed by the typed email's hash, so an unknown email backs off the same way and reveals nothing.
CREATE TABLE reset_backoff (
    tenant_id       uuid NOT NULL REFERENCES tenants,
    email_hash      bytea NOT NULL,
    day_key         date NOT NULL,
    attempts        integer NOT NULL,
    next_allowed_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, email_hash)
);

-- "Allow platform support to access my account" (Doc 06 §1). No row, or none in force: no access.
CREATE TABLE persona_consents (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants,
    user_id    uuid NOT NULL,
    granted_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz, -- null: until turned off
    revoked_at timestamptz,
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, granted_by) REFERENCES users (tenant_id, id)
);
CREATE UNIQUE INDEX one_consent_a_user ON persona_consents (tenant_id, user_id) WHERE revoked_at IS NULL;

-- A platform member viewing a hospital as one of its users (Doc 11 G1, G10).
CREATE TABLE persona_sessions (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          uuid NOT NULL REFERENCES tenants,
    user_id            uuid NOT NULL,
    platform_user_id   uuid NOT NULL,
    platform_user_name text NOT NULL,
    reason             text NOT NULL CHECK (char_length(reason) BETWEEN 3 AND 300),
    can_write          boolean NOT NULL,
    code_hash          bytea NOT NULL UNIQUE,
    session_hash       bytea UNIQUE, -- the cookie's hash, set when the code is redeemed
    code_expires_at    timestamptz NOT NULL,
    created_at         timestamptz NOT NULL,
    redeemed_at        timestamptz,
    expires_at         timestamptz NOT NULL,
    ended_at           timestamptz,
    ended_how          text CHECK (ended_how IN ('exit', 'console', 'consent_off', 'replaced')),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);
CREATE INDEX ON persona_sessions (tenant_id, created_at DESC);
CREATE INDEX ON persona_sessions (created_at DESC);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['access_requests', 'reset_backoff', 'persona_consents', 'persona_sessions'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
    END LOOP;
END $$;

GRANT SELECT, INSERT, UPDATE ON access_requests, reset_backoff, persona_consents, persona_sessions TO hms_app;
