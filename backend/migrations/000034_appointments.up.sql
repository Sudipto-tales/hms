CREATE TABLE appointments (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id),
    branch_id    uuid NOT NULL,
    patient_id   uuid NOT NULL,
    doctor_id    uuid NOT NULL,
    starts_at    timestamptz NOT NULL,
    ends_at      timestamptz NOT NULL CHECK (ends_at > starts_at),
    day          date NOT NULL, -- starts_at's date in India, for the queue
    visit        text NOT NULL CHECK (visit IN ('opd', 'followup')),
    channel      text NOT NULL CHECK (channel IN ('desk', 'phone', 'walk_in', 'online')),
    status       text NOT NULL DEFAULT 'booked' CHECK (status IN ('booked', 'checked_in', 'with_doctor', 'completed', 'no_show', 'cancelled')),
    token        int CHECK (token > 0),
    notes        text NOT NULL DEFAULT '' CHECK (length(notes) <= 300),
    cancel_reason text NOT NULL DEFAULT '' CHECK (length(cancel_reason) <= 200),
    remind       boolean NOT NULL, -- the patient agreed to confirmation and reminder messages
    reminded     smallint NOT NULL DEFAULT 0 CHECK (reminded BETWEEN 0 AND 2), -- 1: the day-before one is sent or not needed; 2: both
    client_key   uuid NOT NULL,
    created_by   uuid NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, client_key),
    CHECK ((status IN ('booked', 'cancelled', 'no_show')) OR token IS NOT NULL),
    CHECK ((status = 'cancelled') = (cancel_reason <> '')),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, patient_id) REFERENCES patients (tenant_id, id),
    FOREIGN KEY (tenant_id, doctor_id) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
-- No double booking: one live appointment per doctor per start time, at any branch.
CREATE UNIQUE INDEX one_booking_a_slot ON appointments (tenant_id, doctor_id, starts_at) WHERE status <> 'cancelled';
-- One token number per doctor per day.
CREATE UNIQUE INDEX one_token ON appointments (tenant_id, doctor_id, day, token) WHERE token IS NOT NULL;
CREATE INDEX appointments_day ON appointments (tenant_id, branch_id, day);
CREATE INDEX appointments_due ON appointments (tenant_id, starts_at) WHERE status = 'booked' AND remind AND reminded < 2;
CREATE INDEX appointments_open ON appointments (tenant_id, day) WHERE status = 'booked';
CREATE INDEX appointments_of ON appointments (tenant_id, patient_id, starts_at DESC);

CREATE TABLE appointment_events (
    id             bigserial PRIMARY KEY,
    tenant_id      uuid NOT NULL REFERENCES tenants(id),
    appointment_id uuid NOT NULL,
    status         text NOT NULL,
    starts_at      timestamptz NOT NULL,
    reason         text NOT NULL DEFAULT '',
    by_user        uuid, -- NULL: the nightly job
    at             timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, appointment_id) REFERENCES appointments (tenant_id, id),
    FOREIGN KEY (tenant_id, by_user) REFERENCES users (tenant_id, id)
);
CREATE INDEX appointment_events_of ON appointment_events (tenant_id, appointment_id, id);

DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['appointments', 'appointment_events'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY tenant_isolation ON %I USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id())', t);
        EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO hms_app', t);
    END LOOP;
END $$;
GRANT USAGE ON SEQUENCE appointment_events_id_seq TO hms_app;
