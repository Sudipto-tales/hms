-- System Check (Doc 13): what is checked, what each run found, and every scheduled job's runs.
CREATE TABLE checkpoints (
    key        text PRIMARY KEY CHECK (key ~ '^[a-z][a-z0-9_.]{1,60}$'),
    grp        text NOT NULL,
    name       text NOT NULL,
    threshold  text NOT NULL,
    every_secs integer NOT NULL CHECK (every_secs BETWEEN 30 AND 86400),
    severity   text NOT NULL CHECK (severity IN ('critical', 'warning')),
    runbook    text NOT NULL,
    retired    boolean NOT NULL DEFAULT false, -- no longer in the code
    synced_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE checkpoint_results (
    key    text NOT NULL REFERENCES checkpoints,
    at     timestamptz NOT NULL,
    status text NOT NULL CHECK (status IN ('ok', 'warn', 'fail', 'unknown')),
    value  text NOT NULL CHECK (char_length(value) <= 200),
    detail text NOT NULL CHECK (char_length(detail) <= 500), -- never patient data: ids and counts only
    took_ms integer NOT NULL CHECK (took_ms >= 0)
) PARTITION BY RANGE (at);
CREATE INDEX ON checkpoint_results (key, at DESC);
CREATE TABLE checkpoint_results_default PARTITION OF checkpoint_results DEFAULT;

-- Daily partitions, so 30 days are kept by dropping whole days.
CREATE FUNCTION checkpoint_partitions(ahead integer, keep integer) RETURNS integer LANGUAGE plpgsql AS $$
DECLARE
    d date;
    made integer := 0;
    r record;
BEGIN
    FOR i IN 0..ahead LOOP
        d := current_date + i;
        IF to_regclass(format('checkpoint_results_%s', to_char(d, 'YYYYMMDD'))) IS NULL THEN
            EXECUTE format('CREATE TABLE %I PARTITION OF checkpoint_results FOR VALUES FROM (%L) TO (%L)',
                'checkpoint_results_' || to_char(d, 'YYYYMMDD'), d, d + 1);
            made := made + 1;
        END IF;
    END LOOP;
    FOR r IN SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
        WHERE i.inhparent = 'checkpoint_results'::regclass AND c.relname ~ '^checkpoint_results_[0-9]{8}$'
          AND to_date(right(c.relname, 8), 'YYYYMMDD') < current_date - keep
    LOOP
        EXECUTE format('DROP TABLE %I', r.relname);
    END LOOP;
    DELETE FROM checkpoint_results_default WHERE at < now() - make_interval(days => keep);
    RETURN made;
END $$;
SELECT checkpoint_partitions(3, 30);
GRANT EXECUTE ON FUNCTION checkpoint_partitions(integer, integer) TO hms_admin;

CREATE TABLE alerts (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    key         text NOT NULL REFERENCES checkpoints,
    severity    text NOT NULL CHECK (severity IN ('critical', 'warning')),
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'ack', 'resolved')),
    message     text NOT NULL CHECK (char_length(message) <= 500),
    opened_at   timestamptz NOT NULL DEFAULT now(),
    acked_by    uuid,
    acked_at    timestamptz,
    resolved_at timestamptz,
    resolved_by uuid -- null: closed by itself after 10 minutes green
);
-- One open alert a check: a failing check never opens a second one.
CREATE UNIQUE INDEX one_alert_a_check ON alerts (key) WHERE status <> 'resolved';

CREATE TABLE job_runs (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job         text NOT NULL CHECK (char_length(job) BETWEEN 1 AND 60),
    started_at  timestamptz NOT NULL,
    finished_at timestamptz,
    status      text NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'ok', 'failed')),
    error       text CHECK (char_length(error) <= 500)
);
CREATE INDEX ON job_runs (job, started_at DESC);

-- The Migrations check compares this with the version the code expects.
GRANT SELECT ON schema_migrations TO hms_admin;
