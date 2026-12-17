-- Patient portal (step 23). An account is a phone number that proved itself with a code. It sees the
-- patients registered with that number (worked out on every request, so a changed number ends it at
-- once) and those the hospital approved here.
CREATE TABLE portal_accounts (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       uuid NOT NULL REFERENCES tenants(id),
    phone           text NOT NULL CHECK (phone ~ '^\+91[6-9][0-9]{9}$'),
    created_at      timestamptz NOT NULL,
    last_sign_in_at timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, phone)
);

-- The session itself is in Redis under this id; the token is stored nowhere.
CREATE TABLE portal_sessions (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    account_id uuid NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at   timestamptz,
    ip         text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    FOREIGN KEY (tenant_id, account_id) REFERENCES portal_accounts (tenant_id, id)
);
CREATE INDEX portal_sessions_of ON portal_sessions (tenant_id, account_id, started_at DESC);

-- A family member with another phone number: asked for by MRN, approved by the hospital.
CREATE TABLE portal_links (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    account_id   uuid NOT NULL,
    mrn          text NOT NULL CHECK (mrn ~ '^[A-Z0-9]{1,8}-[0-9]{6,}$'), -- as typed: it may be nobody's
    relation     text NOT NULL CHECK (relation IN ('mother', 'father', 'spouse', 'son', 'daughter', 'brother', 'sister', 'guardian', 'other')),
    patient_id   uuid, -- set when approved
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'removed')),
    reason       text NOT NULL DEFAULT '' CHECK (length(reason) <= 200),
    requested_at timestamptz NOT NULL,
    decided_by   uuid, -- NULL on a removed link: the person on the portal took it back
    decided_at   timestamptz,
    CHECK (status <> 'approved' OR (patient_id IS NOT NULL AND decided_by IS NOT NULL)),
    CHECK (status <> 'rejected' OR decided_by IS NOT NULL),
    CHECK ((status = 'pending') = (decided_at IS NULL)),
    FOREIGN KEY (tenant_id, account_id) REFERENCES portal_accounts (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, decided_by) REFERENCES users (tenant_id, id)
);
CREATE UNIQUE INDEX one_live_portal_link ON portal_links (tenant_id, account_id, mrn) WHERE status IN ('pending', 'approved');
CREATE INDEX portal_links_status ON portal_links (tenant_id, status, requested_at DESC);

-- A request only moves forward: pending → approved | rejected | removed, approved → removed.
CREATE FUNCTION portal_link_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT (OLD.status = 'pending' AND NEW.status IN ('approved', 'rejected', 'removed') OR OLD.status = 'approved' AND NEW.status = 'removed') THEN
        RAISE EXCEPTION 'a portal link only moves forward' USING ERRCODE = 'P0001';
    END IF;
    IF NEW.account_id <> OLD.account_id OR NEW.mrn <> OLD.mrn OR NEW.relation <> OLD.relation
        OR (OLD.patient_id IS NOT NULL AND NEW.patient_id IS DISTINCT FROM OLD.patient_id) THEN
        RAISE EXCEPTION 'what was asked for never changes' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER portal_link_rules BEFORE UPDATE ON portal_links FOR EACH ROW EXECUTE FUNCTION portal_link_rules();

-- Made by a patient on the portal: no staff member. The account is kept without a foreign key, as
-- modules don't point at each other's tables.
ALTER TABLE appointments ALTER COLUMN created_by DROP NOT NULL;
ALTER TABLE appointments ADD COLUMN portal_account uuid,
    ADD CONSTRAINT appointments_by CHECK (created_by IS NOT NULL OR portal_account IS NOT NULL);
ALTER TABLE appointment_events ADD COLUMN by_portal boolean NOT NULL DEFAULT false;
ALTER TABLE payment_links ALTER COLUMN created_by DROP NOT NULL;
ALTER TABLE payment_links ADD COLUMN portal_account uuid,
    ADD CONSTRAINT payment_links_by CHECK (created_by IS NOT NULL OR portal_account IS NOT NULL);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['portal_accounts', 'portal_sessions', 'portal_links'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hms_app', t);
    END LOOP;
END $$;
