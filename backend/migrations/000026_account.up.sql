-- Step 12c: the hospital's account details, its KYC papers (checked by hand, G30) and bank account.
CREATE TABLE settings_account (
    tenant_id     uuid PRIMARY KEY REFERENCES tenants,
    business_type text NOT NULL DEFAULT '' CHECK (business_type IN ('', 'private_limited', 'llp', 'partnership', 'proprietorship', 'trust', 'government')),
    pan           text CHECK (pan ~ '^[A-Z]{5}[0-9]{4}[A-Z]$'),
    cin           text NOT NULL DEFAULT '' CHECK (char_length(cin) <= 21),
    website       text NOT NULL DEFAULT '' CHECK (char_length(website) <= 200),
    contact_name  text NOT NULL DEFAULT '' CHECK (char_length(contact_name) <= 100),
    designation   text NOT NULL DEFAULT '' CHECK (char_length(designation) <= 80),
    billing_email text NOT NULL DEFAULT '' CHECK (char_length(billing_email) <= 254),
    mobile        text NOT NULL DEFAULT '' CHECK (mobile = '' OR mobile ~ '^\+91[6-9][0-9]{9}$'),
    alt_phone     text NOT NULL DEFAULT '' CHECK (char_length(alt_phone) <= 20),
    line1         text NOT NULL DEFAULT '' CHECK (char_length(line1) <= 150),
    line2         text NOT NULL DEFAULT '' CHECK (char_length(line2) <= 150),
    pin           text NOT NULL DEFAULT '' CHECK (pin = '' OR pin ~ '^[1-9][0-9]{5}$'),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

-- One of each kind; a new upload replaces the old one and is Pending again.
CREATE TABLE settings_kyc (
    tenant_id   uuid NOT NULL REFERENCES tenants,
    kind        text NOT NULL CHECK (kind IN ('pan', 'gst', 'registration', 'cheque')),
    file_key    text NOT NULL,
    file_name   text NOT NULL CHECK (char_length(file_name) BETWEEN 1 AND 120),
    mime        text NOT NULL,
    size_bytes  bigint NOT NULL,
    status      text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'verified', 'rejected')),
    reason      text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 300),
    uploaded_by uuid NOT NULL,
    uploaded_at timestamptz NOT NULL,
    reviewed_by uuid, -- a platform user
    reviewed_at timestamptz,
    PRIMARY KEY (tenant_id, kind),
    CHECK (status <> 'rejected' OR reason <> '')
);

-- The number is sealed with the master key (crypto.Box) and tied to the hospital; only the last 4 are kept plain.
CREATE TABLE settings_bank (
    tenant_id    uuid PRIMARY KEY REFERENCES tenants,
    holder       text NOT NULL CHECK (char_length(holder) BETWEEN 1 AND 120),
    number_box   bytea NOT NULL,
    number_key   text NOT NULL,
    last4        text NOT NULL CHECK (last4 ~ '^[0-9]{4}$'),
    ifsc         text NOT NULL CHECK (ifsc ~ '^[A-Z]{4}0[A-Z0-9]{6}$'),
    account_type text NOT NULL CHECK (account_type IN ('current', 'savings')),
    status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'verified', 'rejected')),
    reason       text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 300),
    changed_by   uuid NOT NULL,
    changed_at   timestamptz NOT NULL,
    reviewed_by  uuid,
    reviewed_at  timestamptz,
    CHECK (status <> 'rejected' OR reason <> '')
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['settings_account', 'settings_kyc', 'settings_bank'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hms_app', t);
    END LOOP;
END $$;

-- The hospital keeps its own GSTIN and billing address (Doc 08: they decide platform invoice tax).
GRANT UPDATE (gstin, state, city, address, updated_at) ON tenants TO hms_app;
