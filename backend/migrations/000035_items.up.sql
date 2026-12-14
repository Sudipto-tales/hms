-- Inventory, part 1 (step 15a): the hospital's item list. Stock comes in 20a.
CREATE TABLE item_categories (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX item_categories_name ON item_categories (tenant_id, lower(name));

CREATE TABLE items (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    code          text NOT NULL CHECK (code ~ '^[A-Z0-9-]{1,20}$'),
    name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
    kind          text NOT NULL CHECK (kind IN ('medicine', 'consumable', 'reagent', 'linen', 'other')),
    generic       text NOT NULL DEFAULT '' CHECK (char_length(generic) <= 120),
    manufacturer  text NOT NULL DEFAULT '' CHECK (char_length(manufacturer) <= 80),
    form          text NOT NULL DEFAULT '' CHECK (char_length(form) <= 40),
    strength      text NOT NULL DEFAULT '' CHECK (char_length(strength) <= 40),
    hsn           text NOT NULL DEFAULT '' CHECK (hsn ~ '^([0-9]{4}|[0-9]{6}|[0-9]{8})?$'),
    gst_bp        integer NOT NULL CHECK (gst_bp IN (0, 500, 1800, 4000)),
    schedule      text NOT NULL CHECK (schedule IN ('none', 'otc', 'g', 'h', 'h1', 'x')),
    barcode       text CHECK (barcode ~ '^[0-9A-Za-z-]{4,40}$'),
    base_unit     text NOT NULL CHECK (char_length(base_unit) BETWEEN 1 AND 20),
    batch_tracked boolean NOT NULL,
    chargeable    boolean NOT NULL,
    category_id   uuid,
    active        boolean NOT NULL DEFAULT true,
    -- Lower-case name, generic, manufacturer, code and barcode, for search.
    search        text NOT NULL,
    version       integer NOT NULL DEFAULT 1,
    client_key    uuid,
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, code),
    UNIQUE (tenant_id, client_key),
    CHECK ((kind = 'medicine') = (schedule <> 'none')),
    FOREIGN KEY (tenant_id, category_id) REFERENCES item_categories (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE UNIQUE INDEX items_barcode ON items (tenant_id, barcode) WHERE barcode IS NOT NULL;
CREATE INDEX items_by_name ON items (tenant_id, name);

-- Packs bigger than the base unit: strip = 10 tablets, box = 100.
CREATE TABLE item_units (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    item_id   uuid NOT NULL,
    name      text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 20),
    per_base  integer NOT NULL CHECK (per_base BETWEEN 2 AND 100000),
    PRIMARY KEY (tenant_id, item_id, name),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id) ON DELETE CASCADE
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['item_categories', 'items', 'item_units'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hms_app', t);
    END LOOP;
END $$;
GRANT DELETE ON item_units TO hms_app;
