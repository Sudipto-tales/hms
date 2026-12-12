DROP TABLE provisioning_runs, seed_templates;
ALTER TABLE tenant_plans DROP COLUMN cycle, DROP COLUMN trial_ends_at;
ALTER TABLE users DROP COLUMN phone;
ALTER TABLE tenants DROP COLUMN city, DROP COLUMN address;
