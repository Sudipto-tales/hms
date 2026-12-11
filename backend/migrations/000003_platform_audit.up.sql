CREATE TABLE platform_audit_log (
    seq         bigint NOT NULL,
    at          timestamptz NOT NULL,
    user_id     uuid,
    action      text NOT NULL,
    target_type text NOT NULL,
    target_id   text NOT NULL,
    ip          text NOT NULL,
    user_agent  text NOT NULL,
    details     jsonb NOT NULL,
    hash        bytea NOT NULL,
    PRIMARY KEY (seq, at)
) PARTITION BY RANGE (at);
CREATE INDEX ON platform_audit_log (user_id, action);

-- Catches rows when nobody created the month's partition: a late job must not block sign-in.
CREATE TABLE platform_audit_log_default PARTITION OF platform_audit_log DEFAULT;

-- The end of the hash chain. Locking this row keeps writers in order; it also reveals a deleted tail.
CREATE TABLE platform_audit_head (
    one  boolean PRIMARY KEY DEFAULT true CHECK (one),
    seq  bigint NOT NULL,
    hash bytea NOT NULL
);
INSERT INTO platform_audit_head (seq, hash) VALUES (0, '');

CREATE FUNCTION platform_audit_partitions(months integer) RETURNS integer LANGUAGE plpgsql AS $$
DECLARE
    start_at timestamp := date_trunc('month', now() AT TIME ZONE 'UTC');
    m        timestamp;
BEGIN
    FOR i IN 0..months LOOP
        m := start_at + make_interval(months => i);
        EXECUTE format('CREATE TABLE IF NOT EXISTS %I PARTITION OF platform_audit_log FOR VALUES FROM (%L) TO (%L)',
            'platform_audit_log_' || to_char(m, 'YYYY_MM'),
            m AT TIME ZONE 'UTC', (m + interval '1 month') AT TIME ZONE 'UTC');
    END LOOP;
    RETURN months + 1;
END $$;
SELECT platform_audit_partitions(3);

CREATE FUNCTION platform_audit_insert_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the audit log is insert-only';
END $$;
CREATE TRIGGER insert_only BEFORE UPDATE OR DELETE ON platform_audit_log
    FOR EACH ROW EXECUTE FUNCTION platform_audit_insert_only();
CREATE TRIGGER no_truncate BEFORE TRUNCATE ON platform_audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION platform_audit_insert_only();
