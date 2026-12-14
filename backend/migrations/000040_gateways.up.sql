-- The hospital's own payment gateways (keys sealed like channel credentials), payment links, and
-- online payments recorded from signed webhooks.
CREATE TABLE payment_gateways (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants,
    provider      text NOT NULL CHECK (provider IN ('razorpay', 'fake')),
    mode          text NOT NULL CHECK (mode IN ('test', 'live')),
    key_hint      text NOT NULL DEFAULT '', -- first characters of the public key id, for the screen
    secrets       bytea NOT NULL,
    secrets_key   text NOT NULL,
    enabled       boolean NOT NULL DEFAULT true,
    is_default    boolean NOT NULL DEFAULT false,
    last_event    text NOT NULL DEFAULT '',
    last_event_at timestamptz,
    updated_by    uuid NOT NULL,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, provider),
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX payment_gateways_one_default ON payment_gateways (tenant_id) WHERE is_default;

CREATE TABLE payment_links (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants,
    branch_id    uuid NOT NULL,
    bill_id      uuid NOT NULL,
    gateway_id   uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('link', 'counter')),
    amount_paise bigint NOT NULL CHECK (amount_paise BETWEEN 100 AND 1000000000),
    purpose      text NOT NULL DEFAULT '' CHECK (char_length(purpose) <= 120),
    phone        text NOT NULL DEFAULT '',
    ref          text NOT NULL, -- the gateway's link id
    url          text NOT NULL,
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'cancelled')),
    expires_at   timestamptz NOT NULL,
    paid_at      timestamptz,
    cancelled_by uuid,
    client_key   uuid NOT NULL,
    created_by   uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, client_key),
    UNIQUE (tenant_id, gateway_id, ref),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, bill_id) REFERENCES bills (tenant_id, id),
    FOREIGN KEY (tenant_id, gateway_id) REFERENCES payment_gateways (tenant_id, id)
);
CREATE INDEX payment_links_bill ON payment_links (tenant_id, bill_id);

-- A link changes only pending → paid or pending → cancelled.
CREATE FUNCTION link_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'payment links are never deleted' USING ERRCODE = 'P0001';
    END IF;
    IF OLD.status <> 'pending' OR NEW.amount_paise <> OLD.amount_paise OR NEW.bill_id <> OLD.bill_id OR NEW.ref <> OLD.ref THEN
        RAISE EXCEPTION 'a paid or cancelled link is final' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER link_rules BEFORE UPDATE OR DELETE ON payment_links FOR EACH ROW EXECUTE FUNCTION link_rules();

-- Online payments: no staff member made them, and the gateway's id makes a repeated webhook a no-op.
ALTER TABLE payments ALTER COLUMN created_by DROP NOT NULL;
ALTER TABLE payments ADD COLUMN gateway_id uuid, ADD COLUMN gateway_ref text, ADD COLUMN link_id uuid,
    ADD COLUMN fee_paise bigint, ADD COLUMN fee_tax_paise bigint,
    ADD CONSTRAINT payments_gateway FOREIGN KEY (tenant_id, gateway_id) REFERENCES payment_gateways (tenant_id, id),
    ADD CONSTRAINT payments_by CHECK (created_by IS NOT NULL OR gateway_ref IS NOT NULL);
CREATE UNIQUE INDEX payments_gateway_ref ON payments (tenant_id, gateway_id, gateway_ref) WHERE gateway_ref IS NOT NULL;

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['payment_gateways', 'payment_links'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
    END LOOP;
END $$;
GRANT SELECT, INSERT, UPDATE ON payment_gateways, payment_links TO hms_app;
