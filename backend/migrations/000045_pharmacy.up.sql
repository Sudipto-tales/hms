-- Pharmacy (step 20): counters, sales (POS and dispensed prescriptions), held bills, returns and the
-- Schedule H1 register. Stock moves only through Inventory's ledger; a sale is paid at the counter
-- (its own bill) or goes to the patient's charges (step 17), never both.

ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_kind_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_kind_check CHECK (kind IN ('receive', 'opening', 'transfer_out', 'transfer_in',
    'adjust', 'count', 'write_off', 'supplier_return', 'sale', 'sale_return'));
ALTER TABLE stock_movements DROP CONSTRAINT stock_movements_ref_type_check;
ALTER TABLE stock_movements ADD CONSTRAINT stock_movements_ref_type_check CHECK (ref_type IN ('grn', 'transfer', 'adjustment', 'supplier_return', 'pharmacy_sale', 'sale_return'));

ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill', 'lab', 'radiology', 'pharmacy'));

CREATE TABLE pharmacies (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    branch_id    uuid NOT NULL,
    location_id  uuid NOT NULL, -- its stock place (kind pharmacy)
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    counter_user uuid,          -- the counter login (G33: one account, one session)
    status       text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused')),
    pause_reason text NOT NULL DEFAULT '' CHECK (char_length(pause_reason) <= 200),
    version      integer NOT NULL DEFAULT 1,
    client_key   uuid,
    created_by   uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, location_id),
    UNIQUE (tenant_id, counter_user),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES stock_locations (tenant_id, id),
    FOREIGN KEY (tenant_id, counter_user) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE UNIQUE INDEX pharmacies_name ON pharmacies (tenant_id, lower(name));

CREATE TABLE pharmacy_sequences (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    kind      text NOT NULL CHECK (kind IN ('PHB', 'PCN')),
    last      bigint NOT NULL,
    PRIMARY KEY (tenant_id, kind)
);

-- A prescription sent to one pharmacy's queue.
CREATE TABLE rx_sends (
    tenant_id       uuid NOT NULL REFERENCES tenants(id),
    prescription_id uuid NOT NULL,
    pharmacy_id     uuid NOT NULL,
    sent_by         uuid NOT NULL,
    sent_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, prescription_id),
    FOREIGN KEY (tenant_id, prescription_id) REFERENCES prescriptions (tenant_id, id),
    FOREIGN KEY (tenant_id, pharmacy_id) REFERENCES pharmacies (tenant_id, id),
    FOREIGN KEY (tenant_id, sent_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX rx_sends_queue ON rx_sends (tenant_id, pharmacy_id, sent_at DESC);

-- A sale never changes once saved; returns are their own rows. Money is in paise.
CREATE TABLE pharmacy_sales (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       uuid NOT NULL REFERENCES tenants(id),
    number          text NOT NULL CHECK (number ~ '^PHB-[0-9]{6,}$'),
    pharmacy_id     uuid NOT NULL,
    branch_id       uuid NOT NULL,
    kind            text NOT NULL CHECK (kind IN ('pos', 'rx')),
    settle          text NOT NULL CHECK (settle IN ('counter', 'charges')),
    prescription_id uuid,
    patient_id      uuid,
    customer        text NOT NULL DEFAULT '' CHECK (char_length(customer) <= 80),
    phone           text NOT NULL DEFAULT '' CHECK (phone ~ '^(\+?[0-9]{10,15})?$'),
    prescriber      text NOT NULL DEFAULT '' CHECK (char_length(prescriber) <= 80),
    prescriber_reg  text NOT NULL DEFAULT '' CHECK (char_length(prescriber_reg) <= 40),
    gross_paise     bigint NOT NULL CHECK (gross_paise >= 0),      -- MRP total before discounts
    discount_paise  bigint NOT NULL CHECK (discount_paise >= 0),
    taxable_paise   bigint NOT NULL CHECK (taxable_paise >= 0),
    tax_paise       bigint NOT NULL CHECK (tax_paise >= 0),
    round_paise     bigint NOT NULL CHECK (round_paise BETWEEN -50 AND 50),
    total_paise     bigint NOT NULL CHECK (total_paise >= 0),
    client_key      uuid NOT NULL,
    sold_by         uuid NOT NULL,
    sold_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    CHECK (settle = 'counter' OR patient_id IS NOT NULL),
    CHECK (kind = 'pos' OR prescription_id IS NOT NULL),
    CHECK (total_paise = taxable_paise + tax_paise + round_paise),
    FOREIGN KEY (tenant_id, pharmacy_id) REFERENCES pharmacies (tenant_id, id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, prescription_id) REFERENCES prescriptions (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, sold_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX pharmacy_sales_day ON pharmacy_sales (tenant_id, pharmacy_id, sold_at DESC);
CREATE UNIQUE INDEX pharmacy_sales_rx ON pharmacy_sales (tenant_id, prescription_id) WHERE prescription_id IS NOT NULL;

CREATE TABLE pharmacy_sale_lines (
    tenant_id      uuid NOT NULL REFERENCES tenants(id),
    sale_id        uuid NOT NULL,
    position       smallint NOT NULL CHECK (position BETWEEN 0 AND 199),
    item_id        uuid NOT NULL,
    batch_id       uuid NOT NULL,
    name           text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
    hsn            text NOT NULL DEFAULT '' CHECK (char_length(hsn) <= 8),
    schedule       text NOT NULL,
    qty            bigint NOT NULL CHECK (qty > 0),                -- base units
    mrp_e4         bigint NOT NULL CHECK (mrp_e4 >= 0),            -- per base unit, GST included
    discount_bp    integer NOT NULL CHECK (discount_bp BETWEEN 0 AND 10000),
    gst_bp         integer NOT NULL CHECK (gst_bp BETWEEN 0 AND 4000),
    amount_paise   bigint NOT NULL CHECK (amount_paise >= 0),      -- after discount, GST included
    taxable_paise  bigint NOT NULL CHECK (taxable_paise >= 0),
    tax_paise      bigint NOT NULL CHECK (tax_paise >= 0),
    PRIMARY KEY (tenant_id, sale_id, position),
    CHECK (amount_paise = taxable_paise + tax_paise),
    FOREIGN KEY (tenant_id, sale_id) REFERENCES pharmacy_sales (tenant_id, id),
    FOREIGN KEY (tenant_id, item_id) REFERENCES items (tenant_id, id),
    FOREIGN KEY (tenant_id, batch_id) REFERENCES stock_batches (tenant_id, id)
);

-- Counter money: payments in, refunds out. Append-only.
CREATE TABLE pharmacy_payments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    sale_id      uuid NOT NULL,
    return_id    uuid,
    kind         text NOT NULL CHECK (kind IN ('payment', 'refund')),
    method       text NOT NULL CHECK (method IN ('cash', 'upi', 'card')),
    amount_paise bigint NOT NULL CHECK (amount_paise > 0),
    reference    text NOT NULL DEFAULT '' CHECK (char_length(reference) <= 60),
    by_user      uuid NOT NULL,
    at           timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind = 'refund') = (return_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, sale_id) REFERENCES pharmacy_sales (tenant_id, id),
    FOREIGN KEY (tenant_id, by_user) REFERENCES users (tenant_id, id)
);
CREATE INDEX pharmacy_payments_sale ON pharmacy_payments (tenant_id, sale_id);

CREATE TABLE sale_returns (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    number       text NOT NULL CHECK (number ~ '^PCN-[0-9]{6,}$'),
    sale_id      uuid NOT NULL,
    reason       text NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200),
    total_paise  bigint NOT NULL CHECK (total_paise > 0),
    client_key   uuid NOT NULL,
    by_user      uuid NOT NULL,
    at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, sale_id) REFERENCES pharmacy_sales (tenant_id, id),
    FOREIGN KEY (tenant_id, by_user) REFERENCES users (tenant_id, id)
);
ALTER TABLE pharmacy_payments ADD FOREIGN KEY (tenant_id, return_id) REFERENCES sale_returns (tenant_id, id);

CREATE TABLE sale_return_lines (
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    return_id    uuid NOT NULL,
    sale_id      uuid NOT NULL,
    position     smallint NOT NULL, -- the sale line
    qty          bigint NOT NULL CHECK (qty > 0),
    amount_paise bigint NOT NULL CHECK (amount_paise >= 0),
    PRIMARY KEY (tenant_id, return_id, position),
    FOREIGN KEY (tenant_id, return_id) REFERENCES sale_returns (tenant_id, id),
    FOREIGN KEY (tenant_id, sale_id, position) REFERENCES pharmacy_sale_lines (tenant_id, sale_id, position)
);
CREATE INDEX sale_return_lines_of ON sale_return_lines (tenant_id, sale_id, position);

-- A paused bill at one counter; lines as the client sent them, checked again on charge.
CREATE TABLE held_bills (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    pharmacy_id uuid NOT NULL,
    label       text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 80),
    lines       jsonb NOT NULL CHECK (jsonb_typeof(lines) = 'array' AND jsonb_array_length(lines) BETWEEN 1 AND 100),
    client_key  uuid NOT NULL,
    by_user     uuid NOT NULL,
    at          timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, pharmacy_id) REFERENCES pharmacies (tenant_id, id),
    FOREIGN KEY (tenant_id, by_user) REFERENCES users (tenant_id, id)
);

-- Schedule H1 (and X) register: written with the sale, never changed. Kept three years.
CREATE TABLE h1_register (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants(id),
    pharmacy_id    uuid NOT NULL,
    sale_id        uuid NOT NULL,
    position       smallint NOT NULL,
    at             timestamptz NOT NULL,
    patient        text NOT NULL CHECK (char_length(patient) BETWEEN 1 AND 80),
    phone          text NOT NULL DEFAULT '',
    prescriber     text NOT NULL CHECK (char_length(prescriber) BETWEEN 1 AND 80),
    prescriber_reg text NOT NULL DEFAULT '',
    item           text NOT NULL,
    schedule       text NOT NULL CHECK (schedule IN ('h1', 'x')),
    batch_no       text NOT NULL,
    qty            bigint NOT NULL CHECK (qty > 0),
    UNIQUE (tenant_id, sale_id, position),
    FOREIGN KEY (tenant_id, pharmacy_id) REFERENCES pharmacies (tenant_id, id),
    FOREIGN KEY (tenant_id, sale_id, position) REFERENCES pharmacy_sale_lines (tenant_id, sale_id, position)
);
CREATE INDEX h1_register_at ON h1_register (tenant_id, pharmacy_id, at DESC);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['pharmacies', 'pharmacy_sequences', 'rx_sends', 'pharmacy_sales', 'pharmacy_sale_lines', 'pharmacy_payments',
        'sale_returns', 'sale_return_lines', 'held_bills', 'h1_register'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT ON %I TO hms_app', t);
    END LOOP;
END $$;
-- Sales, lines, payments, returns and the register are append-only.
GRANT UPDATE ON pharmacies, pharmacy_sequences TO hms_app;
GRANT DELETE ON held_bills TO hms_app;
-- A return locks its sale (SELECT … FOR UPDATE needs an UPDATE grant); the trigger keeps the sale unchanged.
GRANT UPDATE (patient_id) ON pharmacy_sales TO hms_app;
CREATE FUNCTION pharmacy_sale_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'pharmacy sales are final' USING ERRCODE = 'check_violation';
END $$;
CREATE TRIGGER sale_is_final BEFORE UPDATE ON pharmacy_sales FOR EACH ROW EXECUTE FUNCTION pharmacy_sale_is_final();
