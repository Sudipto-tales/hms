-- HR (step 22a): attendance, leave and shift rosters. Money (payroll) comes in the next migration.
-- Half days are the unit everywhere: 2 halves make a day.

CREATE TABLE attendance_rules (
    tenant_id        uuid PRIMARY KEY REFERENCES tenants(id),
    grace_minutes    smallint NOT NULL DEFAULT 15 CHECK (grace_minutes BETWEEN 0 AND 120),
    half_day_minutes smallint NOT NULL DEFAULT 270 CHECK (half_day_minutes BETWEEN 30 AND 600),
    day_starts       smallint NOT NULL DEFAULT 540 CHECK (day_starts BETWEEN 0 AND 1439), -- minutes; for whoever has no shift that day
    day_ends         smallint NOT NULL DEFAULT 1020 CHECK (day_ends BETWEEN 0 AND 1439),
    week_off         smallint[] NOT NULL DEFAULT '{0}' CHECK (week_off <@ '{0,1,2,3,4,5,6}'::smallint[] AND cardinality(week_off) <= 6), -- 0 is Sunday
    exempt_jobs      text[] NOT NULL DEFAULT '{}', -- job types never counted as absent
    starts_on        date NOT NULL, -- nobody is absent before this day
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (day_starts <> day_ends)
);

-- A day belongs to its check-in: a night shift that ends next morning stays one record.
CREATE TABLE attendance_records (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    user_id   uuid NOT NULL,
    day       date NOT NULL,
    branch_id uuid,
    check_in  timestamptz,
    check_out timestamptz,
    source    text NOT NULL CHECK (source IN ('app', 'biometric', 'manual')),
    mark      text CHECK (mark IN ('present', 'half', 'absent')), -- set by HR; null: the times decide
    corrected boolean NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, user_id, day),
    CHECK (check_in IS NOT NULL OR mark IS NOT NULL),
    CHECK (check_out IS NULL OR (check_in IS NOT NULL AND check_out > check_in AND check_out <= check_in + interval '24 hours')),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);
CREATE INDEX attendance_records_day ON attendance_records (tenant_id, day);

CREATE TABLE attendance_corrections (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    user_id    uuid NOT NULL,
    day        date NOT NULL,
    check_in   timestamptz,
    check_out  timestamptz,
    mark       text CHECK (mark IN ('present', 'half', 'absent')),
    was_in     timestamptz, -- what the record said before it was applied
    was_out    timestamptz,
    was_mark   text,
    reason     text NOT NULL CHECK (char_length(reason) BETWEEN 3 AND 200),
    status     text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    asked_by   uuid NOT NULL,
    asked_at   timestamptz NOT NULL,
    decided_by uuid,
    decided_at timestamptz,
    note       text NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    UNIQUE (tenant_id, id),
    CHECK (check_in IS NOT NULL OR mark IS NOT NULL),
    CHECK ((status = 'pending') = (decided_at IS NULL)),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, asked_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, decided_by) REFERENCES users (tenant_id, id)
);
CREATE UNIQUE INDEX one_pending_correction ON attendance_corrections (tenant_id, user_id, day) WHERE status = 'pending';
CREATE INDEX attendance_corrections_recent ON attendance_corrections (tenant_id, asked_at DESC);

-- Months whose pay is being approved or is paid: what they were worked out from may not change.
CREATE TABLE attendance_locks (
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    month     date NOT NULL CHECK (extract(day FROM month) = 1),
    PRIMARY KEY (tenant_id, month)
);

CREATE TABLE leave_types (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants(id),
    name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    paid          boolean NOT NULL,
    yearly_halves smallint CHECK (yearly_halves BETWEEN 0 AND 732), -- null: no limit
    carry_halves  smallint NOT NULL DEFAULT 0 CHECK (carry_halves BETWEEN 0 AND 732),
    max_days      smallint CHECK (max_days BETWEEN 1 AND 366), -- in one request
    notice_days   smallint NOT NULL DEFAULT 0 CHECK (notice_days BETWEEN 0 AND 90),
    every_day     boolean NOT NULL DEFAULT false, -- weekly offs and holidays count too (maternity)
    note          text NOT NULL DEFAULT '' CHECK (char_length(note) <= 120),
    active        boolean NOT NULL DEFAULT true,
    position      smallint NOT NULL DEFAULT 0,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, name)
);

-- What a person brings into a year on top of the yearly days; made when the year is first looked at.
CREATE TABLE leave_balances (
    tenant_id       uuid NOT NULL REFERENCES tenants(id),
    user_id         uuid NOT NULL,
    type_id         uuid NOT NULL,
    year            smallint NOT NULL CHECK (year BETWEEN 2000 AND 2200),
    carried_halves  smallint NOT NULL DEFAULT 0 CHECK (carried_halves BETWEEN 0 AND 732),
    adjusted_halves smallint NOT NULL DEFAULT 0 CHECK (adjusted_halves BETWEEN -732 AND 732),
    PRIMARY KEY (tenant_id, user_id, type_id, year),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, type_id) REFERENCES leave_types (tenant_id, id)
);

CREATE TABLE leave_requests (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       uuid NOT NULL REFERENCES tenants(id),
    user_id         uuid NOT NULL,
    type_id         uuid NOT NULL,
    from_day        date NOT NULL,
    to_day          date NOT NULL CHECK (to_day >= from_day),
    half            boolean NOT NULL DEFAULT false,
    halves          smallint NOT NULL CHECK (halves > 0),
    reason          text NOT NULL CHECK (char_length(reason) BETWEEN 3 AND 200),
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    asked_by        uuid NOT NULL,
    asked_at        timestamptz NOT NULL,
    decided_by      uuid,
    decided_at      timestamptz,
    note            text NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    doctor_leave_id uuid, -- the same days in the doctor's schedule (14)
    client_key      uuid NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, client_key),
    CHECK (NOT half OR from_day = to_day),
    CHECK ((status = 'pending') = (decided_at IS NULL)),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, type_id) REFERENCES leave_types (tenant_id, id),
    FOREIGN KEY (tenant_id, asked_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, decided_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX leave_requests_recent ON leave_requests (tenant_id, asked_at DESC);
CREATE INDEX leave_requests_person ON leave_requests (tenant_id, user_id, from_day DESC);

-- The days a pending or approved request takes. The key keeps two requests off the same day.
CREATE TABLE leave_days (
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    user_id    uuid NOT NULL,
    day        date NOT NULL,
    request_id uuid NOT NULL,
    halves     smallint NOT NULL CHECK (halves IN (1, 2)),
    PRIMARY KEY (tenant_id, user_id, day),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, request_id) REFERENCES leave_requests (tenant_id, id)
);
CREATE INDEX leave_days_request ON leave_days (tenant_id, request_id);
CREATE INDEX leave_days_day ON leave_days (tenant_id, day);

CREATE TABLE shift_templates (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id),
    code      text NOT NULL CHECK (code ~ '^[A-Z0-9]{1,3}$'),
    name      text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    starts    smallint NOT NULL CHECK (starts BETWEEN 0 AND 1439),
    ends      smallint NOT NULL CHECK (ends BETWEEN 0 AND 1439 AND ends <> starts), -- before the start: next morning
    tone      text NOT NULL DEFAULT 'sky' CHECK (tone IN ('teal', 'sky', 'emerald', 'amber', 'violet', 'rose')),
    active    boolean NOT NULL DEFAULT true,
    position  smallint NOT NULL DEFAULT 0,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, code)
);

-- One person's day: what HR is planning, and what staff were told (pub_…, set by publishing).
CREATE TABLE rosters (
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    user_id      uuid NOT NULL,
    day          date NOT NULL,
    shift_id     uuid,
    off          boolean NOT NULL DEFAULT false,
    pub_shift_id uuid,
    pub_off      boolean NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, user_id, day),
    CHECK (NOT (off AND shift_id IS NOT NULL)),
    CHECK (NOT (pub_off AND pub_shift_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, shift_id) REFERENCES shift_templates (tenant_id, id),
    FOREIGN KEY (tenant_id, pub_shift_id) REFERENCES shift_templates (tenant_id, id)
);
CREATE INDEX rosters_day ON rosters (tenant_id, day);

-- asked: waits for the colleague · agreed: waits for the manager. A null shift is a day off.
CREATE TABLE shift_swaps (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id),
    day        date NOT NULL,
    from_user  uuid NOT NULL,
    to_user    uuid NOT NULL CHECK (to_user <> from_user),
    from_shift uuid,
    to_shift   uuid,
    reason     text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
    status     text NOT NULL DEFAULT 'asked' CHECK (status IN ('asked', 'agreed', 'approved', 'declined', 'rejected', 'cancelled')),
    asked_at   timestamptz NOT NULL,
    decided_by uuid,
    decided_at timestamptz,
    client_key uuid NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, client_key),
    CHECK (from_shift IS DISTINCT FROM to_shift),
    CHECK ((status IN ('asked', 'agreed')) = (decided_at IS NULL)),
    FOREIGN KEY (tenant_id, from_user) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, to_user) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, decided_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, from_shift) REFERENCES shift_templates (tenant_id, id),
    FOREIGN KEY (tenant_id, to_shift) REFERENCES shift_templates (tenant_id, id)
);
CREATE UNIQUE INDEX one_open_swap ON shift_swaps (tenant_id, from_user, day) WHERE status IN ('asked', 'agreed');
CREATE INDEX shift_swaps_day ON shift_swaps (tenant_id, day);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['attendance_rules', 'attendance_records', 'attendance_corrections', 'attendance_locks', 'leave_types', 'leave_balances',
        'leave_requests', 'leave_days', 'shift_templates', 'rosters', 'shift_swaps'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT ON %I TO hms_app', t);
    END LOOP;
END $$;
GRANT UPDATE ON attendance_rules, attendance_records, leave_types, leave_balances, shift_templates, rosters TO hms_app;
GRANT UPDATE (status, was_in, was_out, was_mark, decided_by, decided_at, note) ON attendance_corrections TO hms_app;
GRANT UPDATE (status, decided_by, decided_at, note, doctor_leave_id) ON leave_requests TO hms_app;
GRANT UPDATE (status, decided_by, decided_at) ON shift_swaps TO hms_app;
GRANT DELETE ON leave_days, attendance_locks TO hms_app;
