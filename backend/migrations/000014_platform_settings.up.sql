-- One row: who HMS is on its own invoices. Empty until the Owner fills it in; no invoice is issued before.
CREATE TABLE platform_settings (
    id             boolean PRIMARY KEY DEFAULT true CHECK (id),
    legal_name     text NOT NULL CHECK (char_length(legal_name) BETWEEN 1 AND 150),
    gstin          text NOT NULL CHECK (gstin ~ '^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$'),
    state          text NOT NULL CHECK (char_length(state) BETWEEN 1 AND 50),
    address        text NOT NULL CHECK (char_length(address) BETWEEN 1 AND 300),
    email          text NOT NULL DEFAULT '' CHECK (char_length(email) <= 254),
    invoice_prefix text NOT NULL CHECK (invoice_prefix ~ '^[A-Z][A-Z0-9]{1,7}$'),
    by_user        uuid NOT NULL,
    by_name        text NOT NULL,
    updated_at     timestamptz NOT NULL DEFAULT now()
);
