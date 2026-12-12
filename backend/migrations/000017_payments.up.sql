-- Where hospitals send HMS's money. The details are sealed with the master key; only the label and the masked form are plain.
CREATE TABLE payment_accounts (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind       text NOT NULL CHECK (kind IN ('bank', 'upi')),
    label      text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 60),
    masked     text NOT NULL CHECK (char_length(masked) BETWEEN 1 AND 80),
    details    bytea NOT NULL,
    key_id     text NOT NULL,
    active     boolean NOT NULL DEFAULT true,
    is_default boolean NOT NULL DEFAULT false,
    by_user    uuid NOT NULL,
    by_name    text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT default_is_active CHECK (NOT is_default OR active)
);
CREATE UNIQUE INDEX one_default_account ON payment_accounts (is_default) WHERE is_default;
REVOKE DELETE ON payment_accounts FROM hms_admin;

-- One row. Maker–checker (G14) is wanted unless an Owner switches it off; it works only with two eligible members.
CREATE TABLE payment_rules (
    id           boolean PRIMARY KEY DEFAULT true CHECK (id),
    maker_checker boolean NOT NULL DEFAULT true,
    by_name      text NOT NULL DEFAULT 'HMS',
    updated_at   timestamptz NOT NULL DEFAULT now()
);
INSERT INTO payment_rules DEFAULT VALUES;

-- A payment a hospital says it made (or one the console recorded), and what HMS found in the bank.
CREATE TABLE payment_submissions (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    number          bigint NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    tenant_id       uuid NOT NULL REFERENCES tenants,
    invoice_id      uuid NOT NULL,
    source          text NOT NULL CHECK (source IN ('hospital', 'console', 'credit')),
    method          text NOT NULL CHECK (method IN ('upi', 'bank', 'neft', 'imps', 'rtgs', 'cheque', 'credit')),
    utr             text CHECK (utr ~ '^[A-Z0-9]{6,22}$'),
    amount_paise    bigint NOT NULL CHECK (amount_paise > 0),
    paid_on         date NOT NULL,
    account_id      uuid REFERENCES payment_accounts,
    proof_key       text,
    by_user         uuid, -- NULL: HMS itself (a credit)
    by_name         text NOT NULL,
    submitted_at    timestamptz NOT NULL,
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approval', 'verified', 'partial', 'rejected')),
    received_paise  bigint CHECK (received_paise > 0),
    credited_on     date,
    verified_by     uuid,
    verified_name   text,
    verified_at     timestamptz,
    approved_by     uuid,
    approved_name   text,
    reject_reason   text CHECK (char_length(reject_reason) <= 300),
    decided_by_name text,
    decided_at      timestamptz,
    receipt_number  text UNIQUE,
    pdf_key         text,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES platform_invoices (tenant_id, id),
    CONSTRAINT utr_unless_credit CHECK ((method = 'credit') = (utr IS NULL) AND (method = 'credit') = (source = 'credit')),
    CONSTRAINT account_unless_credit CHECK (method = 'credit' OR account_id IS NOT NULL),
    CONSTRAINT decided CHECK ((status IN ('verified', 'partial')) = (received_paise IS NOT NULL AND receipt_number IS NOT NULL)),
    CONSTRAINT checked_by_two CHECK (approved_by IS NULL OR approved_by IS DISTINCT FROM verified_by)
);
-- The same UTR twice from one hospital is a double submit; across hospitals it is only flagged.
CREATE UNIQUE INDEX one_utr_a_hospital ON payment_submissions (tenant_id, utr) WHERE status <> 'rejected';
CREATE INDEX ON payment_submissions (utr);
CREATE INDEX ON payment_submissions (status, submitted_at DESC);
CREATE INDEX ON payment_submissions (tenant_id, submitted_at DESC);

-- A decided payment never changes; its receipt PDF is stored once. A proof is attached once, while pending.
CREATE FUNCTION payment_submission_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP <> 'UPDATE' THEN
        RAISE EXCEPTION 'a payment cannot be removed';
    END IF;
    IF OLD.proof_key IS NOT NULL AND NEW.proof_key IS DISTINCT FROM OLD.proof_key THEN
        RAISE EXCEPTION 'a proof is attached once';
    END IF;
    IF OLD.status IN ('verified', 'partial', 'rejected') AND (
        (to_jsonb(NEW) - 'pdf_key') IS DISTINCT FROM (to_jsonb(OLD) - 'pdf_key')
        OR (OLD.pdf_key IS NOT NULL AND NEW.pdf_key IS DISTINCT FROM OLD.pdf_key)) THEN
        RAISE EXCEPTION 'a decided payment cannot change';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON payment_submissions FOR EACH ROW EXECUTE FUNCTION payment_submission_is_final();
CREATE TRIGGER no_truncate BEFORE TRUNCATE ON payment_submissions FOR EACH STATEMENT EXECUTE FUNCTION payment_submission_is_final();
REVOKE DELETE ON payment_submissions FROM hms_admin;

-- Second approvals: a verified payment above the limit, or switching a subscription on without one.
CREATE TABLE payment_approvals (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants,
    kind           text NOT NULL CHECK (kind IN ('payment', 'activation')),
    submission_id  uuid,
    renews_at      timestamptz,
    reason         text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
    requested_by   uuid NOT NULL,
    requested_name text NOT NULL,
    requested_at   timestamptz NOT NULL,
    status         text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'declined')),
    decided_by     uuid,
    decided_name   text,
    decided_at     timestamptz,
    FOREIGN KEY (tenant_id, submission_id) REFERENCES payment_submissions (tenant_id, id),
    CONSTRAINT what CHECK ((kind = 'payment') = (submission_id IS NOT NULL) AND (kind = 'activation') = (renews_at IS NOT NULL)),
    CONSTRAINT checked_by_two CHECK (decided_by IS NULL OR decided_by <> requested_by)
);
CREATE UNIQUE INDEX one_open_approval ON payment_approvals (tenant_id, kind) WHERE status = 'pending';
REVOKE DELETE ON payment_approvals FROM hms_admin;

-- Money HMS owes a hospital: an overpayment adds, the next invoice takes. The balance is the sum.
CREATE TABLE tenant_credits (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants,
    amount_paise  bigint NOT NULL CHECK (amount_paise <> 0),
    submission_id uuid NOT NULL,
    note          text NOT NULL CHECK (char_length(note) BETWEEN 1 AND 200),
    at            timestamptz NOT NULL,
    FOREIGN KEY (tenant_id, submission_id) REFERENCES payment_submissions (tenant_id, id)
);
CREATE INDEX ON tenant_credits (tenant_id);
CREATE FUNCTION tenant_credits_insert_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'credits are insert-only';
END $$;
CREATE TRIGGER insert_only BEFORE UPDATE OR DELETE ON tenant_credits FOR EACH ROW EXECUTE FUNCTION tenant_credits_insert_only();
CREATE TRIGGER no_truncate BEFORE TRUNCATE ON tenant_credits FOR EACH STATEMENT EXECUTE FUNCTION tenant_credits_insert_only();

ALTER TABLE payment_submissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_submissions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON payment_submissions USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
ALTER TABLE payment_approvals ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_approvals FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON payment_approvals USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
ALTER TABLE tenant_credits ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_credits FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_credits USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- The hospital's admin sends a payment and attaches its proof; only the console decides it.
GRANT SELECT, INSERT ON payment_submissions TO hms_app;
GRANT UPDATE (proof_key) ON payment_submissions TO hms_app;
GRANT USAGE ON SEQUENCE payment_submissions_number_seq TO hms_app;
GRANT SELECT ON tenant_credits TO hms_app;
