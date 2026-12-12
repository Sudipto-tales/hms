-- One per hospital that has a plan. The plan and the billing cycle stay in tenant_plans (modules).
CREATE TABLE subscriptions (
    tenant_id  uuid PRIMARY KEY REFERENCES tenants,
    status     text NOT NULL CHECK (status IN ('trial', 'active', 'due', 'grace', 'expired', 'archived')),
    started_at timestamptz NOT NULL,
    renews_at  timestamptz NOT NULL, -- end of the trial or the paid period
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON subscriptions (renews_at);

CREATE TABLE subscription_events (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants,
    from_status text NOT NULL, -- empty: started
    to_status   text NOT NULL,
    event       text NOT NULL,
    reason      text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
    renews_at   timestamptz NOT NULL, -- after the change
    by_user     uuid, -- NULL: the daily run
    by_name     text NOT NULL,
    at          timestamptz NOT NULL
);
CREATE INDEX ON subscription_events (tenant_id, at DESC);

-- Reminders already sent, so the daily run sends each one once.
CREATE TABLE subscription_notices (
    tenant_id uuid NOT NULL REFERENCES tenants,
    renews_at timestamptz NOT NULL,
    kind      text NOT NULL,
    sent_at   timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, renews_at, kind)
);

CREATE FUNCTION subscription_events_insert_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'subscription events are insert-only';
END $$;
CREATE TRIGGER insert_only BEFORE UPDATE OR DELETE ON subscription_events
    FOR EACH ROW EXECUTE FUNCTION subscription_events_insert_only();

ALTER TABLE subscriptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE subscriptions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON subscriptions USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
ALTER TABLE subscription_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE subscription_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON subscription_events USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());
ALTER TABLE subscription_notices ENABLE ROW LEVEL SECURITY;
ALTER TABLE subscription_notices FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON subscription_notices USING (tenant_id = current_tenant_id()) WITH CHECK (tenant_id = current_tenant_id());

-- The hospital's pages read their own state; only the console and the daily run change it.
GRANT SELECT ON subscriptions TO hms_app;

-- Hospitals that already have a plan.
INSERT INTO subscriptions (tenant_id, status, started_at, renews_at)
SELECT tenant_id, CASE WHEN trial_ends_at > now() THEN 'trial' ELSE 'active' END, changed_at, GREATEST(trial_ends_at, now())
FROM tenant_plans;
