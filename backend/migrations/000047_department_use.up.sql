-- Department use (step 21b): wards and labs ask the store for items, the store issues them as a
-- stock transfer, and using one takes it out of the department's stock. A patient is charged on
-- use, never on issue.

ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_kind_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_kind_check CHECK (kind IN ('receive', 'opening', 'transfer_out', 'transfer_in',
    'adjust', 'count', 'write_off', 'supplier_return', 'sale', 'sale_return', 'use', 'use_return'));
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_ref_type_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_ref_type_check CHECK (ref_type IN ('grn', 'transfer', 'adjustment', 'supplier_return',
    'pharmacy_sale', 'sale_return', 'item_usage'));
ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill', 'lab', 'radiology', 'pharmacy', 'bed', 'item_use'));

CREATE TABLE dept_sequences (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    kind      text NOT NULL CHECK (kind IN ('REQ', 'USE')),
    last      bigint NOT NULL,
    PRIMARY KEY (tenant_id, kind)
);

CREATE TABLE item_requests (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    number       text NOT NULL CHECK (number ~ '^REQ-[0-9]{6,}$'),
    place_id     uuid NOT NULL, -- who asks: a ward or lab stock place
    from_id      uuid NOT NULL CHECK (from_id <> place_id), -- who is asked: a store or pharmacy
    urgent       boolean NOT NULL DEFAULT false,
    note         text NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'partial', 'issued', 'declined', 'cancelled')),
    close_reason text NOT NULL DEFAULT '' CHECK (char_length(close_reason) <= 200),
    created_by   uuid NOT NULL,
    created_at   timestamptz NOT NULL,
    closed_by    uuid,
    closed_at    timestamptz,
    client_key   uuid NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK ((status IN ('open', 'partial')) = (closed_at IS NULL)),
    CHECK (status <> 'declined' OR char_length(close_reason) >= 3),
    FOREIGN KEY (tenant_id, place_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, from_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, closed_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX item_requests_recent ON item_requests (tenant_id, created_at DESC);
CREATE INDEX item_requests_open ON item_requests (tenant_id, created_at) WHERE closed_at IS NULL;

CREATE TABLE item_request_lines (
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    request_id uuid NOT NULL,
    position   smallint NOT NULL,
    item_id    uuid NOT NULL,
    qty        bigint NOT NULL CHECK (qty BETWEEN 1 AND 1000000), -- base units
    issued     bigint NOT NULL DEFAULT 0 CHECK (issued BETWEEN 0 AND qty),
    PRIMARY KEY (tenant_id, request_id, item_id),
    FOREIGN KEY (tenant_id, request_id) REFERENCES item_requests (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id)
);

-- One issue is one stock transfer; a request may take several.
CREATE TABLE item_issues (
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    transfer_id uuid NOT NULL,
    request_id  uuid NOT NULL,
    client_key  uuid NOT NULL,
    PRIMARY KEY (tenant_id, transfer_id),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, transfer_id) REFERENCES stock_transfers (tenant_id, id),
    FOREIGN KEY (tenant_id, request_id) REFERENCES item_requests (tenant_id, id)
);
CREATE INDEX item_issues_of ON item_issues (tenant_id, request_id);

CREATE TABLE item_usages (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants(id),
    number         text NOT NULL CHECK (number ~ '^USE-[0-9]{6,}$'),
    place_id       uuid NOT NULL,
    patient_id     uuid, -- null: used by the department itself
    note           text NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    used_by        uuid NOT NULL,
    used_at        timestamptz NOT NULL,
    client_key     uuid NOT NULL,
    reversed_by    uuid,
    reversed_at    timestamptz,
    reverse_reason text NOT NULL DEFAULT '' CHECK (char_length(reverse_reason) <= 200),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK ((reversed_at IS NULL) = (reversed_by IS NULL)),
    CHECK (reversed_at IS NULL OR char_length(reverse_reason) >= 3),
    FOREIGN KEY (tenant_id, place_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, used_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, reversed_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX item_usages_place ON item_usages (tenant_id, place_id, used_at DESC);
CREATE INDEX item_usages_patient ON item_usages (tenant_id, patient_id, used_at DESC) WHERE patient_id IS NOT NULL;

-- One line per batch taken; a charged line posts one charge.
CREATE TABLE item_usage_lines (
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    usage_id     uuid NOT NULL,
    position     smallint NOT NULL,
    item_id      uuid NOT NULL,
    batch_id     uuid NOT NULL,
    name         text NOT NULL,
    unit         text NOT NULL,
    qty          bigint NOT NULL CHECK (qty > 0),
    cost_e4      bigint NOT NULL CHECK (cost_e4 >= 0), -- per base unit, 1/100 paise
    charge_paise bigint NOT NULL CHECK (charge_paise >= 0), -- with GST; 0 when nothing was charged
    PRIMARY KEY (tenant_id, usage_id, position),
    FOREIGN KEY (tenant_id, usage_id) REFERENCES item_usages (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id),
    FOREIGN KEY (tenant_id, batch_id) REFERENCES stock_batches (tenant_id, id)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['dept_sequences', 'item_requests', 'item_request_lines', 'item_issues', 'item_usages', 'item_usage_lines'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT ON %I TO hms_app', t);
    END LOOP;
END $$;
GRANT UPDATE ON dept_sequences TO hms_app;
GRANT UPDATE (status, close_reason, closed_by, closed_at) ON item_requests TO hms_app;
GRANT UPDATE (issued) ON item_request_lines TO hms_app;
-- A use never changes: it is reversed once, or moved to the real patient by a merge.
GRANT UPDATE (patient_id, reversed_by, reversed_at, reverse_reason) ON item_usages TO hms_app;
CREATE FUNCTION item_usage_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.reversed_at IS NOT NULL AND (NEW.reversed_at, NEW.reversed_by, NEW.reverse_reason) IS DISTINCT FROM (OLD.reversed_at, OLD.reversed_by, OLD.reverse_reason) THEN
        RAISE EXCEPTION 'a use is reversed once' USING ERRCODE = 'P0001';
    END IF;
    IF NEW.patient_id IS DISTINCT FROM OLD.patient_id AND NOT merging_only_patient() THEN
        RAISE EXCEPTION 'a use stays with its patient' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER rules BEFORE UPDATE ON item_usages FOR EACH ROW EXECUTE FUNCTION item_usage_rules();
