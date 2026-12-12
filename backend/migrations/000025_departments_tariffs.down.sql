DROP TABLE settings_tariff_prices, settings_tariffs;
ALTER TABLE settings_tax_rules DROP CONSTRAINT tax_rule_tenant;
ALTER TABLE departments DROP COLUMN head_user_id, DROP COLUMN clinical, DROP COLUMN location;
