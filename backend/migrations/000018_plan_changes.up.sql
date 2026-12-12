-- An upgrade bills only the difference for the days left; it is not a period of its own.
ALTER TABLE platform_invoices ADD COLUMN kind text NOT NULL DEFAULT 'renewal' CHECK (kind IN ('renewal', 'upgrade'));
DROP INDEX one_invoice_a_period;
CREATE UNIQUE INDEX one_invoice_a_period ON platform_invoices (tenant_id, period_start) WHERE status <> 'cancelled' AND kind = 'renewal';

-- A plan change waiting for its invoice to be paid (Doc 08 §6: upgrade once paid, downgrade at renewal).
CREATE TABLE plan_changes (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id          uuid NOT NULL REFERENCES tenants,
    kind               text NOT NULL CHECK (kind IN ('upgrade', 'renewal')),
    status             text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'applied', 'cancelled')),
    from_version_id    uuid NOT NULL REFERENCES plan_versions,
    to_version_id      uuid NOT NULL REFERENCES plan_versions,
    from_cycle         text NOT NULL CHECK (from_cycle IN ('monthly', 'yearly')),
    to_cycle           text NOT NULL CHECK (to_cycle IN ('monthly', 'yearly')),
    from_name          text NOT NULL,
    to_name            text NOT NULL,
    upgrade_invoice_id uuid,
    renewal_invoice_id uuid,
    source             text NOT NULL CHECK (source IN ('console', 'hospital')),
    by_user            uuid NOT NULL,
    by_name            text NOT NULL,
    requested_at       timestamptz NOT NULL,
    decided_at         timestamptz,
    note               text NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    FOREIGN KEY (tenant_id, upgrade_invoice_id) REFERENCES platform_invoices (tenant_id, id),
    FOREIGN KEY (tenant_id, renewal_invoice_id) REFERENCES platform_invoices (tenant_id, id),
    CHECK ((kind = 'upgrade') = (upgrade_invoice_id IS NOT NULL)),
    CHECK ((status = 'pending') = (decided_at IS NULL))
);
CREATE UNIQUE INDEX one_pending_change ON plan_changes (tenant_id) WHERE status = 'pending';
CREATE INDEX ON plan_changes (tenant_id, requested_at DESC);

ALTER TABLE plan_changes ENABLE ROW LEVEL SECURITY;
ALTER TABLE plan_changes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON plan_changes USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT ON plan_changes TO hms_app;
