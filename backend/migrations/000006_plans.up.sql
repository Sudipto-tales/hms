CREATE TABLE plans (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    category   text NOT NULL REFERENCES categories,
    name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    popular    boolean NOT NULL DEFAULT false,
    retired    boolean NOT NULL DEFAULT false, -- kept by its hospitals, not offered to others
    sort       integer NOT NULL DEFAULT 100,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX plans_name ON plans (category, lower(name));

CREATE TABLE plan_versions (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    plan_id           uuid NOT NULL REFERENCES plans,
    version           integer NOT NULL CHECK (version > 0),
    rev               integer NOT NULL DEFAULT 1, -- counts saves of a draft
    price_month_paise bigint CHECK (price_month_paise BETWEEN 100 AND 1000000000), -- before GST
    price_year_paise  bigint CHECK (price_year_paise BETWEEN 100 AND 10000000000),
    max_branches      integer CHECK (max_branches > 0), -- limits: NULL is unlimited
    max_users         integer CHECK (max_users > 0),
    storage_gb        integer CHECK (storage_gb > 0),
    modules           text[] NOT NULL,
    published_at      timestamptz, -- NULL: draft
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (plan_id, version),
    CONSTRAINT both_prices_or_custom CHECK ((price_month_paise IS NULL) = (price_year_paise IS NULL))
);
CREATE UNIQUE INDEX one_draft ON plan_versions (plan_id) WHERE published_at IS NULL;

-- Hospitals pay by a published version, so it never changes.
CREATE FUNCTION plan_version_is_final() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.published_at IS NOT NULL THEN
        RAISE EXCEPTION 'a published plan version cannot change';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER final BEFORE UPDATE OR DELETE ON plan_versions FOR EACH ROW EXECUTE FUNCTION plan_version_is_final();

-- Doc 08 §1.1 and §2.1.
WITH std AS (
    SELECT string_to_array('patients doctors appointments emr prescriptions portal lab ipd emergency dispense counters '
        'inventory attendance payroll shifts branches reports', ' ') AS m
), pro AS (
    SELECT m || string_to_array('radiology nursing ot purchase department_use pos schedh', ' ') AS m FROM std
), seed (name, popular, sort, month, year, branches, users, gb, modules) AS (
    SELECT 'Hospital Standard', false, 1, 699900, 6999000, 2, 75, 100, m FROM std
    UNION ALL SELECT 'Hospital Pro', true, 2, 999900, 9999000, 5, 150, 200, m FROM pro
    UNION ALL SELECT 'Enterprise', false, 3, NULL, NULL, NULL, NULL, NULL,
        m || string_to_array('tele insurance bloodbank ambulance', ' ') FROM pro
), p AS (
    INSERT INTO plans (category, name, popular, sort) SELECT 'hospital', name, popular, sort FROM seed RETURNING id, name
)
INSERT INTO plan_versions (plan_id, version, price_month_paise, price_year_paise, max_branches, max_users, storage_gb, modules, published_at)
SELECT p.id, 1, month, year, branches, users, gb, modules, now() FROM seed JOIN p USING (name);
