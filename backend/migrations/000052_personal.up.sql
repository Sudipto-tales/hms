-- Step 24c: what belongs to one signed-in person: their bell and their own choices.
CREATE TABLE user_notifications (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    user_id    uuid NOT NULL,
    kind       text NOT NULL CHECK (kind ~ '^[a-z_]{3,40}$'),
    params     jsonb NOT NULL DEFAULT '{}', -- order numbers, dates, counts: never a patient's name
    link       text NOT NULL CHECK (link ~ '^/[a-zA-Z0-9/_?=&-]{0,200}$'),
    created_at timestamptz NOT NULL,
    read_at    timestamptz,
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);
CREATE INDEX user_notifications_of ON user_notifications (tenant_id, user_id, created_at DESC);

CREATE TABLE user_preferences (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    user_id   uuid NOT NULL,
    lang      text NOT NULL DEFAULT 'en' CHECK (lang IN ('en', 'hi', 'bn')),
    storage   text NOT NULL DEFAULT 'device' CHECK (storage IN ('device', 'gdrive', 'onedrive', 'dropbox')),
    folder    text NOT NULL DEFAULT '' CHECK (char_length(folder) <= 500),
    toured    boolean NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, user_id),
    CHECK ((storage = 'device') = (folder = '')),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['user_notifications', 'user_preferences'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hms_app', t);
    END LOOP;
END $$;
