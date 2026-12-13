-- Days a password lasts (demo: 90); 0: never expires.
ALTER TABLE settings_security ADD COLUMN password_days smallint NOT NULL DEFAULT 90 CHECK (password_days = 0 OR password_days BETWEEN 30 AND 365);
