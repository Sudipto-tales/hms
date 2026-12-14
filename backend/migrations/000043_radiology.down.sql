ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill', 'lab'));
DROP TABLE rad_critical_acks;
DROP TABLE rad_reports;
DROP TABLE rad_images;
DROP TABLE rad_orders;
DROP TABLE rad_sequences;
DROP FUNCTION rad_is_final();
DROP FUNCTION rad_order_rules();
