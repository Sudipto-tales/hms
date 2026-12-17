-- created_by stays nullable: rows made on the portal have none, and making it required would fail.
ALTER TABLE payment_links DROP CONSTRAINT payment_links_by, DROP COLUMN portal_account;
ALTER TABLE appointment_events DROP COLUMN by_portal;
ALTER TABLE appointments DROP CONSTRAINT appointments_by, DROP COLUMN portal_account;
DROP TABLE portal_links, portal_sessions, portal_accounts;
DROP FUNCTION portal_link_rules();
