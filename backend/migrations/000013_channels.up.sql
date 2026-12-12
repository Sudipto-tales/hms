-- Each hospital's own email, SMS and WhatsApp accounts, and which message goes where (Doc 07).

-- Adding a provider is a row here plus an adapter in internal/notify; the console builds its form from `fields`.
CREATE TABLE channel_providers (
    key     text PRIMARY KEY,
    channel text NOT NULL CHECK (channel IN ('email', 'sms', 'whatsapp')),
    name    text NOT NULL,
    fields  jsonb NOT NULL, -- [{key, label, type, required, secret, hint}]
    sort    integer NOT NULL
);
INSERT INTO channel_providers (key, channel, name, sort, fields) VALUES
('smtp', 'email', 'SMTP', 1, '[
  {"key": "host", "label": "Server", "type": "text", "required": true, "hint": "smtp.example.com"},
  {"key": "port", "label": "Port", "type": "number", "required": true, "hint": "587"},
  {"key": "username", "label": "Username", "type": "text", "required": false},
  {"key": "password", "label": "Password", "type": "text", "required": false, "secret": true},
  {"key": "from_email", "label": "From email", "type": "email", "required": true, "hint": "no-reply@hospital.com"},
  {"key": "from_name", "label": "From name", "type": "text", "required": false}]'),
('msg91', 'sms', 'MSG91', 2, '[
  {"key": "auth_key", "label": "Auth key", "type": "text", "required": true, "secret": true},
  {"key": "sender_id", "label": "Sender ID (DLT)", "type": "sender", "required": true, "hint": "SUNHOS"}]'),
('meta_whatsapp', 'whatsapp', 'Meta Cloud API', 3, '[
  {"key": "phone_number_id", "label": "Phone number ID", "type": "digits", "required": true},
  {"key": "access_token", "label": "Access token", "type": "text", "required": true, "secret": true},
  {"key": "waba_id", "label": "WhatsApp business account ID", "type": "digits", "required": true}]');

CREATE TABLE tenant_channels (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants,
    channel        text NOT NULL,
    provider       text NOT NULL REFERENCES channel_providers,
    label          text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 40),
    settings       jsonb NOT NULL,    -- the fields that aren't secret
    secrets        bytea NOT NULL,    -- the secret fields as JSON, sealed with internal/crypto; the row's id is bound in
    key_id         text NOT NULL,
    hints          jsonb NOT NULL,    -- the last 4 characters of each secret, to show
    status         text NOT NULL DEFAULT 'unverified' CHECK (status IN ('unverified', 'verified', 'failing')),
    last_tested_at timestamptz,
    last_error     text NOT NULL DEFAULT '',
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, channel, label),
    UNIQUE (tenant_id, id)
);

CREATE TABLE tenant_routing (
    tenant_id uuid NOT NULL REFERENCES tenants,
    purpose   text NOT NULL CHECK (purpose IN ('otp', 'appointment', 'report', 'billing', 'marketing', 'alert')),
    primary_id  uuid NOT NULL,
    fallback_id uuid CHECK (fallback_id <> primary_id),
    PRIMARY KEY (tenant_id, purpose),
    FOREIGN KEY (tenant_id, primary_id) REFERENCES tenant_channels (tenant_id, id),
    FOREIGN KEY (tenant_id, fallback_id) REFERENCES tenant_channels (tenant_id, id)
);

-- SMS and WhatsApp send only texts approved at the provider (DLT, Meta); `ref` names it there.
CREATE TABLE notification_templates (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants,
    key       text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{1,49}$'),
    channel   text NOT NULL CHECK (channel IN ('email', 'sms', 'whatsapp')),
    subject   text NOT NULL DEFAULT '',
    body      text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    ref       text NOT NULL DEFAULT '',
    language  text NOT NULL DEFAULT 'en',
    approved  boolean NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, key, channel)
);

-- One row per message. The recipient and the data are erased once it is sent or given up.
CREATE TABLE notification_log (
    id           uuid NOT NULL DEFAULT gen_random_uuid(),
    at           timestamptz NOT NULL DEFAULT now(),
    tenant_id    uuid NOT NULL REFERENCES tenants,
    purpose      text NOT NULL,
    template     text NOT NULL,
    email        text NOT NULL DEFAULT '',
    phone        text NOT NULL DEFAULT '',
    shown_to     text NOT NULL,  -- masked, kept
    data         jsonb NOT NULL DEFAULT '{}',
    status       text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed')),
    channel_id   uuid,
    provider     text NOT NULL DEFAULT '',
    attempts     integer NOT NULL DEFAULT 0,
    on_fallback  boolean NOT NULL DEFAULT false,
    error        text NOT NULL DEFAULT '',
    provider_ref text NOT NULL DEFAULT '',
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id, at)
) PARTITION BY RANGE (at);
CREATE INDEX ON notification_log (tenant_id, at DESC);
CREATE TABLE notification_log_default PARTITION OF notification_log DEFAULT;

CREATE FUNCTION notification_log_partitions(months integer) RETURNS integer LANGUAGE plpgsql
    SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    start_at timestamp := date_trunc('month', now() AT TIME ZONE 'UTC');
    m        timestamp;
BEGIN
    FOR i IN 0..months LOOP
        m := start_at + make_interval(months => i);
        EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF notification_log FOR VALUES FROM (%L) TO (%L)',
            'notification_log_' || to_char(m, 'YYYY_MM'),
            m AT TIME ZONE 'UTC', (m + interval '1 month') AT TIME ZONE 'UTC');
    END LOOP;
    RETURN months + 1;
END $$;
REVOKE EXECUTE ON FUNCTION notification_log_partitions(integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION notification_log_partitions(integer) TO hms_admin;
SELECT notification_log_partitions(3);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['tenant_channels', 'tenant_routing', 'notification_templates', 'notification_log'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
    END LOOP;
END $$;

GRANT SELECT, UPDATE ON tenant_channels TO hms_app;
GRANT SELECT ON tenant_routing, notification_templates TO hms_app;
GRANT SELECT, INSERT, UPDATE ON notification_log TO hms_app;
