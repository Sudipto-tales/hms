-- Doctors are users with job type 'doctor'; these tables add their clinical details and hours (step 14).
CREATE TABLE doctor_profiles (
    tenant_id      uuid NOT NULL REFERENCES tenants,
    user_id        uuid NOT NULL,
    specialty      text NOT NULL CHECK (char_length(specialty) BETWEEN 1 AND 60),
    reg_no         text NOT NULL CHECK (reg_no ~ '^[A-Z0-9/.-]{4,30}$'),
    council        text NOT NULL DEFAULT '' CHECK (char_length(council) <= 80),
    qualification  text NOT NULL DEFAULT '' CHECK (char_length(qualification) <= 120),
    fee_paise      bigint NOT NULL CHECK (fee_paise BETWEEN 0 AND 10000000),
    followup_paise bigint NOT NULL CHECK (followup_paise BETWEEN 0 AND 10000000),
    followup_days  integer NOT NULL CHECK (followup_days BETWEEN 0 AND 90),
    room           text NOT NULL DEFAULT '' CHECK (char_length(room) <= 40),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, user_id),
    UNIQUE (tenant_id, reg_no),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);

-- Weekday 0 is Monday. A doctor's sessions never overlap, across branches too: the API checks
-- that with the profile row locked.
CREATE TABLE doctor_schedules (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants,
    user_id      uuid NOT NULL,
    branch_id    uuid NOT NULL,
    weekday      smallint NOT NULL CHECK (weekday BETWEEN 0 AND 6),
    starts       time NOT NULL,
    ends         time NOT NULL CHECK (ends > starts),
    slot_minutes smallint NOT NULL CHECK (slot_minutes IN (5, 10, 15, 20, 30, 45, 60)),
    max_patients smallint CHECK (max_patients BETWEEN 1 AND 500),
    UNIQUE (tenant_id, user_id, weekday, starts),
    FOREIGN KEY (tenant_id, user_id) REFERENCES doctor_profiles (tenant_id, user_id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);
CREATE INDEX ON doctor_schedules (tenant_id, branch_id);

CREATE TABLE doctor_leaves (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants,
    user_id    uuid NOT NULL,
    from_day   date NOT NULL,
    to_day     date NOT NULL CHECK (to_day >= from_day AND to_day - from_day < 366),
    reason     text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, user_id) REFERENCES doctor_profiles (tenant_id, user_id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX ON doctor_leaves (tenant_id, user_id, to_day);

-- One date at one branch: 'off', or hours that replace that weekday's sessions there.
CREATE TABLE schedule_exceptions (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants,
    user_id      uuid NOT NULL,
    branch_id    uuid NOT NULL,
    day          date NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('off', 'hours')),
    starts       time,
    ends         time,
    slot_minutes smallint CHECK (slot_minutes IN (5, 10, 15, 20, 30, 45, 60)),
    max_patients smallint CHECK (max_patients BETWEEN 1 AND 500),
    note         text NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    UNIQUE (tenant_id, user_id, branch_id, day),
    CHECK (kind = 'off' AND starts IS NULL AND ends IS NULL AND slot_minutes IS NULL AND max_patients IS NULL
        OR kind = 'hours' AND starts IS NOT NULL AND ends > starts AND slot_minutes IS NOT NULL),
    FOREIGN KEY (tenant_id, user_id) REFERENCES doctor_profiles (tenant_id, user_id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['doctor_profiles', 'doctor_schedules', 'doctor_leaves', 'schedule_exceptions'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO hms_app', t);
    END LOOP;
END $$;
