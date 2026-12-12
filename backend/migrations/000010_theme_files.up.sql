-- What a hospital uploaded. The bytes are in object storage, under key.
CREATE TABLE files (
    tenant_id   uuid NOT NULL REFERENCES tenants,
    key         text NOT NULL,
    type        text NOT NULL,
    size        bigint NOT NULL CHECK (size > 0),
    sha256      bytea NOT NULL,
    uploaded_by uuid NOT NULL, -- a hospital's user, or one of the HMS team
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, key),
    CONSTRAINT in_its_own_folder CHECK (starts_with(key, 'tenant/' || tenant_id::text || '/'))
);

CREATE TABLE tenant_themes (
    tenant_id      uuid PRIMARY KEY REFERENCES tenants,
    display_name   text NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 100),
    primary_color  text NOT NULL CHECK (primary_color ~ '^#[0-9a-f]{6}$'),
    accent_color   text NOT NULL CHECK (accent_color ~ '^#[0-9a-f]{6}$'),
    logo_key       text,
    favicon_key    text,
    background_key text, -- the sign-in page's
    updated_by     uuid NOT NULL,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, logo_key) REFERENCES files (tenant_id, key),
    FOREIGN KEY (tenant_id, favicon_key) REFERENCES files (tenant_id, key),
    FOREIGN KEY (tenant_id, background_key) REFERENCES files (tenant_id, key)
);

ALTER TABLE files ENABLE ROW LEVEL SECURITY;
ALTER TABLE files FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON files USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- Only the HMS team changes a theme, so hms_app gets no rights on it.
ALTER TABLE tenant_themes ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_themes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_themes USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

GRANT SELECT, INSERT, DELETE ON files TO hms_app;
