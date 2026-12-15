DROP INDEX IF EXISTS patients_merged_into, pharmacy_sales_patient, stock_movements_patient, payments_patient;
DROP TABLE discharge_summaries, bed_stays, admissions, er_visits, er_settings, er_bays, ipd_sequences, patient_merges;

ALTER TABLE charges DROP CONSTRAINT charges_source_check;
ALTER TABLE charges ADD CONSTRAINT charges_source_check CHECK (source IN ('consultation', 'tariff', 'rebill', 'lab', 'radiology', 'pharmacy'));

REVOKE UPDATE (patient_id) ON stock_movements, bills, payments FROM hms_app;
DROP TRIGGER merge_only ON stock_movements;
DROP TRIGGER merge_only ON pharmacy_sales;
CREATE TRIGGER sale_is_final BEFORE UPDATE ON pharmacy_sales FOR EACH ROW EXECUTE FUNCTION pharmacy_sale_is_final();
DROP FUNCTION patient_merge_only();

DROP TRIGGER rules_update ON rad_orders;
DROP TRIGGER rules ON rad_orders;
CREATE TRIGGER rules BEFORE UPDATE OR DELETE ON rad_orders FOR EACH ROW EXECUTE FUNCTION rad_order_rules();

CREATE OR REPLACE FUNCTION encounter_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'signed' THEN
        RAISE EXCEPTION 'a signed consultation cannot change' USING ERRCODE = 'P0001';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION prescription_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR (to_jsonb(NEW) - 'status') <> (to_jsonb(OLD) - 'status')
       OR NOT (OLD.status = NEW.status OR OLD.status = 'issued' AND NEW.status IN ('sent', 'dispensed') OR OLD.status = 'sent' AND NEW.status = 'dispensed') THEN
        RAISE EXCEPTION 'an issued prescription cannot change' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION bill_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'an issued bill can''t change' USING ERRCODE = 'P0001';
END $$;

CREATE OR REPLACE FUNCTION charge_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'charges are never deleted' USING ERRCODE = 'P0001';
    END IF;
    IF (NEW.tenant_id, NEW.branch_id, NEW.patient_id, NEW.source, NEW.source_ref, NEW.visit_at, NEW.qty, NEW.rate_paise, NEW.exempt, NEW.tax_bp, NEW.description, NEW.code, NEW.created_at)
        IS DISTINCT FROM (OLD.tenant_id, OLD.branch_id, OLD.patient_id, OLD.source, OLD.source_ref, OLD.visit_at, OLD.qty, OLD.rate_paise, OLD.exempt, OLD.tax_bp, OLD.description, OLD.code, OLD.created_at) THEN
        RAISE EXCEPTION 'a charge''s amount can''t change' USING ERRCODE = 'P0001';
    END IF;
    IF OLD.status <> 'unbilled' AND NEW.status IS DISTINCT FROM OLD.status THEN
        RAISE EXCEPTION 'a billed or cancelled charge stays so' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION lab_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'lab orders and samples never change' USING ERRCODE = 'P0001';
END $$;

DROP FUNCTION merging_only_patient();

ALTER TABLE patients DROP CONSTRAINT patients_phone_check;
ALTER TABLE patients ADD CONSTRAINT patients_phone_check CHECK (phone ~ '^\+91[6-9][0-9]{9}$');
ALTER TABLE patients DROP COLUMN merged_into;
ALTER TABLE patients DROP COLUMN temporary;
