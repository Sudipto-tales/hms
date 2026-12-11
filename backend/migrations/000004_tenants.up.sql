CREATE TABLE categories (
    code   text PRIMARY KEY,
    name   text NOT NULL,
    active boolean NOT NULL DEFAULT false
);
INSERT INTO categories (code, name, active) VALUES
    ('hospital', 'Hospital', true), ('clinic', 'Clinic', false), ('shop', 'Medical Shop', false);

CREATE TABLE reserved_slugs (slug citext PRIMARY KEY);
INSERT INTO reserved_slugs (slug) SELECT unnest(string_to_array(
    'www api admin app mail smtp status docs help support cdn static assets dev staging test demo', ' '));

CREATE TABLE tenants (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug           citext NOT NULL UNIQUE
                   CHECK (slug::text ~ '^[a-z][a-z0-9]*(-[a-z0-9]+)*$' AND char_length(slug::text) BETWEEN 3 AND 30),
    name           text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    category       text NOT NULL DEFAULT 'hospital' REFERENCES categories,
    status         text NOT NULL DEFAULT 'setup'
                   CHECK (status IN ('provisioning', 'setup', 'live', 'inactive', 'deleted')),
    isolation_tier text NOT NULL DEFAULT 'shared' CHECK (isolation_tier IN ('shared', 'dedicated')),
    timezone       text NOT NULL DEFAULT 'Asia/Kolkata',
    gstin          text CHECK (gstin ~ '^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]$'),
    state          text CHECK (char_length(state) BETWEEN 1 AND 50),
    live_at        timestamptz, -- first go-live: from then on the slug is fixed
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT live_needs_date CHECK (status <> 'live' OR live_at IS NOT NULL)
);

CREATE TABLE branches (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    status     text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, name)
);

CREATE TABLE departments (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants,
    branch_id  uuid NOT NULL,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    status     text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, branch_id, name),
    -- Foreign keys ignore row-level security, so the hospital is part of the key.
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id)
);

CREATE TABLE tenant_status_events (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants,
    from_status text NOT NULL,
    to_status   text NOT NULL,
    reason      text NOT NULL,
    note        text NOT NULL CHECK (char_length(note) <= 500),
    by_user     uuid NOT NULL,
    by_name     text NOT NULL, -- as it was then
    at          timestamptz NOT NULL
);
CREATE INDEX ON tenant_status_events (tenant_id, at DESC);
