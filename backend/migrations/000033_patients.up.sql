-- Gap-free MRNs: the counter row is locked and moved inside the registering transaction.
CREATE TABLE mrn_sequences (
    tenant_id uuid PRIMARY KEY REFERENCES tenants(id),
    next      bigint NOT NULL DEFAULT 1 CHECK (next > 0)
);

CREATE TABLE patients (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants(id),
    mrn            text NOT NULL CHECK (mrn ~ '^[A-Z0-9]{1,8}-[0-9]{6,}$'),
    name           text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    dob            date,
    sex            text NOT NULL CHECK (sex IN ('F', 'M', 'O')),
    blood_group    text CHECK (blood_group IN ('A+', 'A-', 'B+', 'B-', 'O+', 'O-', 'AB+', 'AB-')),
    phone          text NOT NULL CHECK (phone ~ '^\+91[6-9][0-9]{9}$'),
    address        text NOT NULL DEFAULT '' CHECK (length(address) <= 300),
    allergies      text NOT NULL DEFAULT '' CHECK (length(allergies) <= 300),
    chronic        text NOT NULL DEFAULT '' CHECK (length(chronic) <= 300),
    home_branch_id uuid NOT NULL,
    client_key     uuid NOT NULL,
    version        int NOT NULL DEFAULT 1,
    created_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, mrn),
    UNIQUE (tenant_id, client_key),
    FOREIGN KEY (tenant_id, home_branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX patients_phone ON patients (tenant_id, phone);
CREATE INDEX patients_recent ON patients (tenant_id, created_at DESC);

-- Search terms (patients.termsOf): each name word, the mobile (10 digits and last 4) and the MRN, matched by prefix.
-- Under row security a LIKE (not leakproof) can't use an index; text comparisons can.
CREATE TABLE patient_search_terms (
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    patient_id uuid NOT NULL,
    term       text COLLATE "C" NOT NULL CHECK (length(term) BETWEEN 1 AND 100),
    PRIMARY KEY (tenant_id, term, patient_id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX patient_search_terms_of ON patient_search_terms (tenant_id, patient_id);


-- Aadhaar keeps only its last 4 digits (Aadhaar Act s.29); other IDs are sealed.
CREATE TABLE patient_identifiers (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    patient_id uuid NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('aadhaar', 'abha', 'voter', 'passport')),
    last4      text NOT NULL CHECK (last4 ~ '^[A-Z0-9]{4}$'),
    sealed     bytea,
    key_id     text,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((kind = 'aadhaar') = (sealed IS NULL)),
    CHECK ((sealed IS NULL) = (key_id IS NULL)),
    UNIQUE (tenant_id, patient_id, kind),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);

CREATE TABLE next_of_kin (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    patient_id uuid NOT NULL,
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    relation   text NOT NULL DEFAULT '' CHECK (length(relation) <= 30),
    phone      text CHECK (phone ~ '^\+91[6-9][0-9]{9}$'),
    UNIQUE (tenant_id, patient_id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id)
);

CREATE TABLE insurance_policies (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    patient_id uuid NOT NULL,
    payer      text NOT NULL CHECK (length(payer) BETWEEN 1 AND 60),
    policy_no  text NOT NULL DEFAULT '' CHECK (length(policy_no) <= 40),
    UNIQUE (tenant_id, patient_id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id)
);

CREATE TABLE patient_consents (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    patient_id   uuid NOT NULL,
    purpose      text NOT NULL CHECK (purpose IN ('care', 'share', 'marketing')),
    granted_at   timestamptz NOT NULL DEFAULT now(),
    granted_by   uuid NOT NULL,
    withdrawn_at timestamptz,
    withdrawn_by uuid,
    CHECK ((withdrawn_at IS NULL) = (withdrawn_by IS NULL)),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, granted_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, withdrawn_by) REFERENCES users (tenant_id, id)
);
CREATE UNIQUE INDEX one_live_consent ON patient_consents (tenant_id, patient_id, purpose) WHERE withdrawn_at IS NULL;
CREATE INDEX patient_consents_of ON patient_consents (tenant_id, patient_id);

-- Removing a file only hides it: it may be part of the medical record.
CREATE TABLE patient_files (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    patient_id  uuid NOT NULL,
    file_key    text NOT NULL UNIQUE,
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    mime        text NOT NULL CHECK (mime IN ('application/pdf', 'image/png', 'image/jpeg')),
    size_bytes  bigint NOT NULL CHECK (size_bytes > 0),
    uploaded_by uuid NOT NULL,
    uploaded_at timestamptz NOT NULL DEFAULT now(),
    removed_at  timestamptz,
    removed_by  uuid,
    CHECK ((removed_at IS NULL) = (removed_by IS NULL)),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, uploaded_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, removed_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX patient_files_of ON patient_files (tenant_id, patient_id, uploaded_at DESC);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['mrn_sequences', 'patients', 'patient_search_terms', 'patient_identifiers', 'next_of_kin', 'insurance_policies', 'patient_consents', 'patient_files'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hms_app', t);
    END LOOP;
END $$;
GRANT DELETE ON patient_search_terms, patient_identifiers, next_of_kin, insurance_policies TO hms_app;
