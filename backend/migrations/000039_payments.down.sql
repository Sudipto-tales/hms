DROP TABLE IF EXISTS day_closures, credit_notes, payments, doc_sequences;
ALTER TABLE charges DISABLE TRIGGER charge_rules;
DELETE FROM charges WHERE source = 'rebill';
ALTER TABLE charges ENABLE TRIGGER charge_rules;
ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff'));
