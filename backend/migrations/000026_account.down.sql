REVOKE UPDATE (gstin, state, city, address, updated_at) ON tenants FROM hms_app;
DROP TABLE settings_bank, settings_kyc, settings_account;
