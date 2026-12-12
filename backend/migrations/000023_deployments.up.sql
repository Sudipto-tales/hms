-- Deployments (26a): every API and worker start writes what it runs. CI fills in the rest later (step 26).
CREATE TABLE deployments (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    service        text NOT NULL CHECK (service IN ('api', 'worker')),
    version        text NOT NULL CHECK (char_length(version) BETWEEN 1 AND 60),
    commit         text NOT NULL DEFAULT '' CHECK (char_length(commit) <= 40),
    env            text NOT NULL CHECK (char_length(env) BETWEEN 1 AND 20),
    schema_version bigint NOT NULL,
    migration      text NOT NULL CHECK (char_length(migration) <= 120),
    host           text NOT NULL CHECK (char_length(host) <= 120),
    deployed_by    text NOT NULL CHECK (char_length(deployed_by) BETWEEN 1 AND 100),
    started_at     timestamptz NOT NULL
);
CREATE INDEX ON deployments (started_at DESC);
