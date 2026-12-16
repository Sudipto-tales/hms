-- Step 22b: payroll. Money in paise, unpaid time in half days.

CREATE TABLE statutory_settings (
    tenant_id   uuid PRIMARY KEY REFERENCES tenants(id),
    rates       jsonb NOT NULL,
    reviewed_by text NOT NULL DEFAULT '' CHECK (char_length(reviewed_by) <= 100),
    reviewed_on date,
    updated_by  uuid NOT NULL,
    updated_at  timestamptz NOT NULL,
    CHECK ((reviewed_by = '') = (reviewed_on IS NULL)),
    FOREIGN KEY (tenant_id, updated_by) REFERENCES users (tenant_id, id)
);

-- What someone earns a month, from a month on.
CREATE TABLE salary_structures (
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    user_id    uuid NOT NULL,
    from_month date NOT NULL CHECK (extract(day FROM from_month) = 1),
    basic      bigint NOT NULL CHECK (basic > 0),
    hra        bigint NOT NULL CHECK (hra >= 0),
    special    bigint NOT NULL CHECK (special >= 0),
    pf         boolean NOT NULL,
    esi        boolean NOT NULL,
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, user_id, from_month),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, updated_by) REFERENCES users (tenant_id, id)
);

-- opening_*: pay and tax of this financial year from before HMS, or from another employer.
CREATE TABLE pay_profiles (
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    user_id       uuid NOT NULL,
    pan           text NOT NULL DEFAULT '',
    uan           text NOT NULL DEFAULT '',
    esi_no        text NOT NULL DEFAULT '',
    bank_name     text NOT NULL DEFAULT '' CHECK (char_length(bank_name) <= 100),
    ifsc          text NOT NULL DEFAULT '',
    account       bytea,
    account_key   text NOT NULL DEFAULT '',
    last4         text NOT NULL DEFAULT '',
    last_day      date,
    opening_fy    int NOT NULL DEFAULT 0,
    opening_gross bigint NOT NULL DEFAULT 0 CHECK (opening_gross >= 0),
    opening_tds   bigint NOT NULL DEFAULT 0 CHECK (opening_tds >= 0),
    updated_by    uuid NOT NULL,
    updated_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, user_id),
    CHECK ((account IS NULL) = (last4 = '') AND (account IS NULL) = (ifsc = '')),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, updated_by) REFERENCES users (tenant_id, id)
);

-- HR's own count of a month's unpaid half days, instead of the one from attendance.
CREATE TABLE pay_overrides (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    month     date NOT NULL,
    user_id   uuid NOT NULL,
    halves    int NOT NULL CHECK (halves BETWEEN 0 AND 62),
    reason    text NOT NULL CHECK (char_length(reason) BETWEEN 3 AND 200),
    set_by    uuid NOT NULL,
    set_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, month, user_id),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, set_by) REFERENCES users (tenant_id, id)
);

CREATE TABLE payroll_runs (
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    month        date NOT NULL CHECK (extract(day FROM month) = 1),
    status       text NOT NULL CHECK (status IN ('processed', 'approved', 'published')),
    processed_by uuid NOT NULL,
    processed_at timestamptz NOT NULL,
    approved_by  uuid,
    approved_at  timestamptz,
    published_by uuid,
    published_at timestamptz,
    PRIMARY KEY (tenant_id, month),
    CHECK ((status = 'processed') = (approved_at IS NULL)),
    CHECK ((status = 'published') = (published_at IS NOT NULL)),
    FOREIGN KEY (tenant_id, processed_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, approved_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, published_by) REFERENCES users (tenant_id, id)
);

-- A payslip holds everything it was made from, so later changes to a person or a rate never reach it.
CREATE TABLE payslips (
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    month        date NOT NULL,
    user_id      uuid NOT NULL,
    code         text NOT NULL,
    name         text NOT NULL,
    job_type     text NOT NULL,
    branch_id    uuid,
    days         int NOT NULL,
    lop_halves   int NOT NULL CHECK (lop_halves BETWEEN 0 AND days * 2),
    basic        bigint NOT NULL,
    hra          bigint NOT NULL,
    special      bigint NOT NULL,
    gross        bigint NOT NULL,
    lop          bigint NOT NULL,
    earned       bigint NOT NULL,
    pf           bigint NOT NULL,
    esi          bigint NOT NULL,
    pt           bigint NOT NULL,
    tds          bigint NOT NULL,
    net          bigint NOT NULL CHECK (net >= 0),
    employer_pf  bigint NOT NULL,
    employer_esi bigint NOT NULL,
    pan          text NOT NULL,
    uan          text NOT NULL,
    esi_no       text NOT NULL,
    bank_name    text NOT NULL,
    ifsc         text NOT NULL,
    account      bytea,
    account_key  text NOT NULL,
    last4        text NOT NULL,
    PRIMARY KEY (tenant_id, month, user_id),
    CHECK (gross = basic + hra + special AND earned = gross - lop AND net = earned - pf - esi - pt - tds),
    FOREIGN KEY (tenant_id, month) REFERENCES payroll_runs (tenant_id, month),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);
CREATE INDEX payslips_person ON payslips (tenant_id, user_id, month);

CREATE FUNCTION payslip_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE s text; t uuid; m date;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        RAISE EXCEPTION 'a payslip never changes' USING ERRCODE = 'P0001';
    ELSIF TG_OP = 'INSERT' THEN t := NEW.tenant_id; m := NEW.month;
    ELSE t := OLD.tenant_id; m := OLD.month;
    END IF;
    SELECT status INTO s FROM payroll_runs WHERE tenant_id = t AND month = m;
    IF s = 'published' OR (TG_OP = 'INSERT' AND s <> 'processed') THEN
        RAISE EXCEPTION 'the payslips of an approved or published month cannot change' USING ERRCODE = 'P0001';
    END IF;
    RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
END $$;
CREATE TRIGGER payslip_final BEFORE INSERT OR UPDATE OR DELETE ON payslips FOR EACH ROW EXECUTE FUNCTION payslip_is_final();

CREATE FUNCTION payroll_run_rules() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.status <> 'processed' THEN
            RAISE EXCEPTION 'a pay run starts as processed' USING ERRCODE = 'P0001';
        END IF;
        RETURN NEW;
    END IF;
    IF OLD.status = 'published' THEN
        RAISE EXCEPTION 'a published pay run never changes' USING ERRCODE = 'P0001';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    IF (NEW.tenant_id, NEW.month, NEW.processed_by, NEW.processed_at) IS DISTINCT FROM (OLD.tenant_id, OLD.month, OLD.processed_by, OLD.processed_at)
       OR NOT (OLD.status = 'processed' AND NEW.status = 'approved' OR OLD.status = 'approved' AND NEW.status = 'published')
       OR OLD.status = 'approved' AND (NEW.approved_by, NEW.approved_at) IS DISTINCT FROM (OLD.approved_by, OLD.approved_at) THEN
        RAISE EXCEPTION 'a pay run goes processed, approved, published' USING ERRCODE = 'P0001';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER payroll_run_step BEFORE INSERT OR UPDATE OR DELETE ON payroll_runs FOR EACH ROW EXECUTE FUNCTION payroll_run_rules();

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['statutory_settings', 'salary_structures', 'pay_profiles', 'pay_overrides', 'payroll_runs', 'payslips'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT ON %I TO hms_app', t);
    END LOOP;
END $$;
GRANT UPDATE ON statutory_settings, salary_structures, pay_profiles, pay_overrides TO hms_app;
GRANT UPDATE (status, approved_by, approved_at, published_by, published_at) ON payroll_runs TO hms_app;
GRANT DELETE ON pay_overrides, payroll_runs, payslips TO hms_app;
