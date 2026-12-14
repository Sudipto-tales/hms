-- Inventory, part 2 (step 20a): stock places, batches, the ledger, transfers, adjustments,
-- suppliers, purchase orders, goods received, supplier returns and payments.
-- Stock is never edited: every change is a stock_movements row, and stock_balances is its cached total.

CREATE TABLE inventory_settings (
    tenant_id          uuid PRIMARY KEY REFERENCES tenants(id),
    -- Purchase orders above this total, and adjustments, write-offs and count differences above this
    -- cost value, wait for someone else's approval. 0 means every one does.
    po_limit_paise     bigint NOT NULL DEFAULT 5000000 CHECK (po_limit_paise BETWEEN 0 AND 100000000000),
    adjust_limit_paise bigint NOT NULL DEFAULT 200000 CHECK (adjust_limit_paise BETWEEN 0 AND 100000000000),
    updated_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE stock_sequences (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    kind      text NOT NULL CHECK (kind IN ('GRN', 'TRF', 'ADJ', 'PO', 'DN', 'SP')),
    last      bigint NOT NULL,
    PRIMARY KEY (tenant_id, kind)
);

CREATE TABLE stock_locations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    branch_id  uuid NOT NULL,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    kind       text NOT NULL CHECK (kind IN ('store', 'pharmacy', 'ward', 'lab')),
    active     boolean NOT NULL DEFAULT true,
    client_key uuid,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE UNIQUE INDEX stock_locations_name ON stock_locations (tenant_id, branch_id, lower(name));

-- The reorder level of an item at one place, in base units.
CREATE TABLE location_items (
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    location_id   uuid NOT NULL,
    item_id       uuid NOT NULL,
    reorder_level bigint NOT NULL CHECK (reorder_level BETWEEN 0 AND 100000000),
    PRIMARY KEY (tenant_id, location_id, item_id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id)
);

CREATE TABLE suppliers (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    gstin        text NOT NULL DEFAULT '' CHECK (gstin ~ '^([0-9]{2}[A-Z0-9]{13})?$'),
    drug_licence text NOT NULL DEFAULT '' CHECK (char_length(drug_licence) <= 60),
    phone        text NOT NULL DEFAULT '' CHECK (phone ~ '^(\+?[0-9]{10,15})?$'),
    email        text NOT NULL DEFAULT '' CHECK (char_length(email) <= 254),
    address      text NOT NULL DEFAULT '' CHECK (char_length(address) <= 300),
    active       boolean NOT NULL DEFAULT true,
    version      integer NOT NULL DEFAULT 1,
    client_key   uuid,
    created_by   uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE UNIQUE INDEX suppliers_name ON suppliers (tenant_id, lower(name));

CREATE TABLE purchase_orders (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    number        text NOT NULL CHECK (number ~ '^PO-[0-9]{6,}$'),
    supplier_id   uuid NOT NULL,
    location_id   uuid NOT NULL,
    status        text NOT NULL CHECK (status IN ('draft', 'pending', 'approved', 'partial', 'received', 'cancelled')),
    note          text NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    total_paise   bigint NOT NULL CHECK (total_paise >= 0), -- estimate, with GST
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    approved_by   uuid,
    approved_at   timestamptz,
    cancel_reason text NOT NULL DEFAULT '' CHECK (char_length(cancel_reason) <= 200),
    version       integer NOT NULL DEFAULT 1,
    client_key    uuid,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK (approved_by IS NULL OR approved_by <> created_by),
    FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers (tenant_id, id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, approved_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX purchase_orders_recent ON purchase_orders (tenant_id, created_at DESC);

CREATE TABLE po_lines (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    po_id      uuid NOT NULL,
    item_id    uuid NOT NULL,
    qty        bigint NOT NULL CHECK (qty BETWEEN 1 AND 100000000), -- base units
    unit       text NOT NULL CHECK (char_length(unit) BETWEEN 1 AND 20),
    per_base   integer NOT NULL CHECK (per_base BETWEEN 1 AND 100000),
    rate_paise bigint NOT NULL CHECK (rate_paise BETWEEN 0 AND 10000000000), -- per unit above, before GST
    gst_bp     integer NOT NULL CHECK (gst_bp IN (0, 500, 1800, 4000)),
    received   bigint NOT NULL DEFAULT 0 CHECK (received >= 0),
    position   integer NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, po_id, item_id),
    CHECK (qty % per_base = 0),
    FOREIGN KEY (tenant_id, po_id) REFERENCES purchase_orders (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id)
);

-- A goods received note: one supplier invoice into one place. Opening stock has no supplier.
CREATE TABLE grns (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    number        text NOT NULL CHECK (number ~ '^GRN-[0-9]{6,}$'),
    kind          text NOT NULL CHECK (kind IN ('purchase', 'opening')),
    location_id   uuid NOT NULL,
    supplier_id   uuid,
    po_id         uuid,
    invoice_no    text NOT NULL DEFAULT '' CHECK (char_length(invoice_no) <= 40),
    invoice_date  date,
    taxable_paise bigint NOT NULL CHECK (taxable_paise >= 0),
    gst_paise     bigint NOT NULL CHECK (gst_paise >= 0),
    total_paise   bigint NOT NULL CHECK (total_paise = taxable_paise + gst_paise),
    received_by   uuid NOT NULL,
    received_at   timestamptz NOT NULL,
    client_key    uuid,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK ((kind = 'purchase') = (supplier_id IS NOT NULL AND invoice_no <> '' AND invoice_date IS NOT NULL)),
    CHECK (kind = 'purchase' OR po_id IS NULL),
    FOREIGN KEY (tenant_id, location_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers (tenant_id, id),
    FOREIGN KEY (tenant_id, po_id) REFERENCES purchase_orders (tenant_id, id),
    FOREIGN KEY (tenant_id, received_by) REFERENCES users (tenant_id, id)
);
-- The same supplier invoice can't be received twice.
CREATE UNIQUE INDEX grns_invoice ON grns (tenant_id, supplier_id, lower(invoice_no)) WHERE kind = 'purchase';
CREATE INDEX grns_recent ON grns (tenant_id, received_at DESC);

-- One batch per received line. Costs and MRP are per base unit in 1/100 paise (₹1.8667 = 18667),
-- because a strip's price divided by its tablets rarely comes out in whole paise.
CREATE TABLE stock_batches (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    item_id       uuid NOT NULL,
    grn_id        uuid NOT NULL,
    po_line_id    uuid,
    supplier_id   uuid,
    batch_no      text NOT NULL CHECK (batch_no ~ '^([A-Z0-9/-]{1,30})?$'),
    expiry        date,
    qty           bigint NOT NULL CHECK (qty BETWEEN 1 AND 100000000), -- received, base units
    unit          text NOT NULL CHECK (char_length(unit) BETWEEN 1 AND 20),
    per_base      integer NOT NULL CHECK (per_base BETWEEN 1 AND 100000),
    rate_paise    bigint NOT NULL CHECK (rate_paise BETWEEN 0 AND 10000000000), -- per unit above, before GST
    mrp_paise     bigint NOT NULL CHECK (mrp_paise BETWEEN 0 AND 10000000000),  -- per unit above
    gst_bp        integer NOT NULL CHECK (gst_bp IN (0, 500, 1800, 4000)),
    taxable_paise bigint NOT NULL CHECK (taxable_paise >= 0),
    gst_paise     bigint NOT NULL CHECK (gst_paise >= 0),
    cost_e4       bigint NOT NULL CHECK (cost_e4 >= 0),
    mrp_e4        bigint NOT NULL CHECK (mrp_e4 >= 0),
    position      integer NOT NULL,
    created_at    timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    CHECK (qty % per_base = 0),
    CHECK ((batch_no = '') = (expiry IS NULL)),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id),
    FOREIGN KEY (tenant_id, grn_id) REFERENCES grns (tenant_id, id),
    FOREIGN KEY (tenant_id, po_line_id) REFERENCES po_lines (tenant_id, id),
    FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers (tenant_id, id)
);
CREATE INDEX stock_batches_no ON stock_batches (tenant_id, batch_no) WHERE batch_no <> '';
CREATE INDEX stock_batches_item ON stock_batches (tenant_id, item_id);

-- The cached total per place and batch. Only the ledger functions change it, in the same transaction.
CREATE TABLE stock_balances (
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    location_id uuid NOT NULL,
    batch_id    uuid NOT NULL,
    item_id     uuid NOT NULL,
    qty         bigint NOT NULL CHECK (qty >= 0),
    PRIMARY KEY (tenant_id, location_id, batch_id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, batch_id) REFERENCES stock_batches (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id)
);
CREATE INDEX stock_balances_item ON stock_balances (tenant_id, location_id, item_id) WHERE qty > 0;

-- The ledger. The app may only read and append.
CREATE TABLE stock_movements (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    at            timestamptz NOT NULL,
    location_id   uuid NOT NULL,
    batch_id      uuid NOT NULL,
    item_id       uuid NOT NULL,
    qty           bigint NOT NULL CHECK (qty <> 0),
    balance_after bigint NOT NULL CHECK (balance_after >= 0),
    kind          text NOT NULL CHECK (kind IN ('receive', 'opening', 'transfer_out', 'transfer_in', 'adjust', 'count', 'write_off', 'supplier_return')),
    ref_type      text NOT NULL CHECK (ref_type IN ('grn', 'transfer', 'adjustment', 'supplier_return')),
    ref_id        uuid NOT NULL,
    ref_no        text NOT NULL,
    note          text NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    patient_id    uuid, -- filled by dispensing and use (steps 20, 21b): batch recall finds the patients
    by_user       uuid NOT NULL,
    FOREIGN KEY (tenant_id, location_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, batch_id) REFERENCES stock_batches (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, by_user) REFERENCES users (tenant_id, id)
);
CREATE INDEX stock_movements_place ON stock_movements (tenant_id, location_id, at DESC);
CREATE INDEX stock_movements_batch ON stock_movements (tenant_id, batch_id);

CREATE TABLE stock_transfers (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    number       text NOT NULL CHECK (number ~ '^TRF-[0-9]{6,}$'),
    from_id      uuid NOT NULL,
    to_id        uuid NOT NULL CHECK (to_id <> from_id),
    status       text NOT NULL CHECK (status IN ('sent', 'received')),
    note         text NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    sent_by      uuid NOT NULL,
    sent_at      timestamptz NOT NULL,
    received_by  uuid,
    received_at  timestamptz,
    client_key   uuid,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK ((status = 'received') = (received_at IS NOT NULL)),
    FOREIGN KEY (tenant_id, from_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, to_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, sent_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, received_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX stock_transfers_recent ON stock_transfers (tenant_id, sent_at DESC);

CREATE TABLE stock_transfer_lines (
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    transfer_id   uuid NOT NULL,
    batch_id      uuid NOT NULL,
    item_id       uuid NOT NULL,
    sent          bigint NOT NULL CHECK (sent > 0),
    received      bigint CHECK (received BETWEEN 0 AND sent),
    PRIMARY KEY (tenant_id, transfer_id, batch_id),
    FOREIGN KEY (tenant_id, transfer_id) REFERENCES stock_transfers (tenant_id, id),
    FOREIGN KEY (tenant_id, batch_id) REFERENCES stock_batches (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id)
);

-- Adjustments, write-offs and stock counts: posted at once, or waiting for approval above the limit.
CREATE TABLE stock_adjustments (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    number        text NOT NULL CHECK (number ~ '^ADJ-[0-9]{6,}$'),
    location_id   uuid NOT NULL,
    kind          text NOT NULL CHECK (kind IN ('adjust', 'write_off', 'count')),
    status        text NOT NULL CHECK (status IN ('pending', 'posted', 'rejected')),
    reason        text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 60),
    note          text NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    value_e4      bigint NOT NULL, -- net cost of the change, signed
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL,
    decided_by    uuid,
    decided_at    timestamptz,
    reject_reason text NOT NULL DEFAULT '' CHECK (char_length(reject_reason) <= 200),
    client_key    uuid,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK (decided_by IS NULL OR decided_by <> created_by),
    CHECK ((status = 'pending') = (decided_at IS NULL)),
    FOREIGN KEY (tenant_id, location_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, decided_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX stock_adjustments_recent ON stock_adjustments (tenant_id, created_at DESC);

CREATE TABLE stock_adjustment_lines (
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    adjustment_id uuid NOT NULL,
    batch_id      uuid NOT NULL,
    item_id       uuid NOT NULL,
    qty           bigint NOT NULL, -- the change; 0 only on a count that matched
    system_qty    bigint NOT NULL CHECK (system_qty >= 0),
    PRIMARY KEY (tenant_id, adjustment_id, batch_id),
    FOREIGN KEY (tenant_id, adjustment_id) REFERENCES stock_adjustments (tenant_id, id),
    FOREIGN KEY (tenant_id, batch_id) REFERENCES stock_batches (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id)
);

-- A debit note: stock sent back to the supplier, at cost with its GST, off what the hospital owes.
CREATE TABLE supplier_returns (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    number      text NOT NULL CHECK (number ~ '^DN-[0-9]{6,}$'),
    supplier_id uuid NOT NULL,
    location_id uuid NOT NULL,
    batch_id    uuid NOT NULL,
    qty         bigint NOT NULL CHECK (qty > 0),
    value_paise bigint NOT NULL CHECK (value_paise >= 0),
    note        text NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    created_by  uuid NOT NULL,
    created_at  timestamptz NOT NULL,
    client_key  uuid,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers (tenant_id, id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, batch_id) REFERENCES stock_batches (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);

CREATE TABLE supplier_payments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    number       text NOT NULL CHECK (number ~ '^SP-[0-9]{6,}$'),
    supplier_id  uuid NOT NULL,
    amount_paise bigint NOT NULL CHECK (amount_paise > 0),
    mode         text NOT NULL CHECK (mode IN ('bank', 'upi', 'cheque', 'cash')),
    reference    text NOT NULL DEFAULT '' CHECK (char_length(reference) <= 60),
    paid_on      date NOT NULL,
    note         text NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    created_by   uuid NOT NULL,
    created_at   timestamptz NOT NULL,
    client_key   uuid,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);

-- The nightly check's last answer per hospital: balances that differ from the ledger.
CREATE TABLE stock_reconcile (
    tenant_id  uuid PRIMARY KEY REFERENCES tenants(id),
    checked_at timestamptz NOT NULL,
    mismatches integer NOT NULL CHECK (mismatches >= 0)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['inventory_settings', 'stock_sequences', 'stock_locations', 'location_items', 'suppliers', 'purchase_orders',
        'po_lines', 'grns', 'stock_batches', 'stock_balances', 'stock_movements', 'stock_transfers', 'stock_transfer_lines',
        'stock_adjustments', 'stock_adjustment_lines', 'supplier_returns', 'supplier_payments', 'stock_reconcile'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT ON %I TO hms_app', t);
    END LOOP;
END $$;
-- The ledger, batches, received notes, returns and payments are append-only: no UPDATE, no DELETE.
GRANT UPDATE ON inventory_settings, stock_sequences, stock_locations, suppliers, purchase_orders, po_lines,
    stock_balances, stock_transfers, stock_transfer_lines, stock_adjustments, stock_reconcile TO hms_app;
GRANT DELETE ON location_items, po_lines TO hms_app;
GRANT UPDATE ON location_items TO hms_app;
