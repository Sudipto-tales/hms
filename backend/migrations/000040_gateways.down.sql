DROP INDEX IF EXISTS payments_gateway_ref;
ALTER TABLE payments DISABLE TRIGGER payment_is_final;
DELETE FROM payments WHERE gateway_ref IS NOT NULL;
ALTER TABLE payments ENABLE TRIGGER payment_is_final;
ALTER TABLE payments DROP CONSTRAINT IF EXISTS payments_by, DROP CONSTRAINT IF EXISTS payments_gateway,
    DROP COLUMN IF EXISTS gateway_id, DROP COLUMN IF EXISTS gateway_ref, DROP COLUMN IF EXISTS link_id,
    DROP COLUMN IF EXISTS fee_paise, DROP COLUMN IF EXISTS fee_tax_paise;
ALTER TABLE payments ALTER COLUMN created_by SET NOT NULL;
DROP TABLE IF EXISTS payment_links, payment_gateways;
DROP FUNCTION IF EXISTS link_rules();
