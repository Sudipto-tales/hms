DROP TABLE plan_changes;
DROP INDEX one_invoice_a_period;
CREATE UNIQUE INDEX one_invoice_a_period ON platform_invoices (tenant_id, period_start) WHERE status <> 'cancelled';
ALTER TABLE platform_invoices DROP COLUMN kind;
