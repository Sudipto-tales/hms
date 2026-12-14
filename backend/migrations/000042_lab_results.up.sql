-- Lab results (step 19b). Each save of a test's results is a new version; a version is frozen once
-- verified, and only a verified version is ever shown outside the lab. Each line copies the range
-- it was judged against, so a later change to the test list never changes a report.

CREATE TABLE lab_results (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id),
    item_id     uuid NOT NULL,
    version     smallint NOT NULL CHECK (version BETWEEN 1 AND 99),
    lines       jsonb NOT NULL CHECK (jsonb_typeof(lines) = 'array' AND jsonb_array_length(lines) BETWEEN 1 AND 40),
    remark      text NOT NULL DEFAULT '' CHECK (char_length(remark) <= 300),
    reason      text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200), -- why a released report was corrected
    abnormal    boolean NOT NULL,
    critical    boolean NOT NULL,
    entered_by  uuid NOT NULL,
    entered_at  timestamptz NOT NULL,
    verified_by uuid,
    verified_at timestamptz,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, item_id, version),
    CHECK ((verified_by IS NULL) = (verified_at IS NULL)),
    CHECK (abnormal OR NOT critical),
    FOREIGN KEY (tenant_id, item_id) REFERENCES lab_order_items (tenant_id, id),
    FOREIGN KEY (tenant_id, entered_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, verified_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX lab_results_critical ON lab_results (tenant_id, entered_at DESC) WHERE critical;

-- Only the verification may be added to a saved version, once; nothing is ever deleted.
CREATE FUNCTION lab_result_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'lab results are never deleted' USING ERRCODE = 'P0001';
    END IF;
    IF OLD.verified_at IS NOT NULL
        OR (NEW.id, NEW.tenant_id, NEW.item_id, NEW.version, NEW.lines, NEW.remark, NEW.reason, NEW.abnormal, NEW.critical, NEW.entered_by, NEW.entered_at)
        IS DISTINCT FROM (OLD.id, OLD.tenant_id, OLD.item_id, OLD.version, OLD.lines, OLD.remark, OLD.reason, OLD.abnormal, OLD.critical, OLD.entered_by, OLD.entered_at) THEN
        RAISE EXCEPTION 'a saved lab result can''t change' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER rules BEFORE UPDATE OR DELETE ON lab_results FOR EACH ROW EXECUTE FUNCTION lab_result_rules();

-- A doctor's acknowledgement of one critical result version.
CREATE TABLE lab_critical_acks (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    result_id uuid NOT NULL,
    ack_by    uuid NOT NULL,
    ack_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, result_id),
    FOREIGN KEY (tenant_id, result_id) REFERENCES lab_results (tenant_id, id),
    FOREIGN KEY (tenant_id, ack_by) REFERENCES users (tenant_id, id)
);
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON lab_critical_acks FOR EACH ROW EXECUTE FUNCTION lab_is_final();

-- The patient's report message goes once per order, when its last test is released.
ALTER TABLE lab_orders ADD COLUMN reported_at timestamptz;
DROP TRIGGER final ON lab_orders;
CREATE FUNCTION lab_order_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR OLD.reported_at IS NOT NULL OR NEW.reported_at IS NULL
        OR (to_jsonb(NEW) - 'reported_at') IS DISTINCT FROM (to_jsonb(OLD) - 'reported_at') THEN
        RAISE EXCEPTION 'lab orders never change' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON lab_orders FOR EACH ROW EXECUTE FUNCTION lab_order_rules();

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['lab_results', 'lab_critical_acks'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hms_app', t);
    END LOOP;
END $$;
