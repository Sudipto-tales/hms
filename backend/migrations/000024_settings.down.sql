DROP TABLE settings_security, settings_holidays, settings_hours, settings_billing, settings_tax_rules, settings_profile;
DROP INDEX one_main_branch;
ALTER TABLE branches DROP COLUMN main, DROP COLUMN area;
