ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill'));
DROP TABLE lab_order_items;
DROP TABLE lab_samples;
DROP TABLE lab_orders;
DROP TABLE lab_sequences;
DROP TABLE lab_tests;
DROP FUNCTION lab_item_rules();
DROP FUNCTION lab_is_final();
