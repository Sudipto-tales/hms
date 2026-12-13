-- Someone who may add staff but not give logins or roles asks an admin (demo "Request login", "Role pending").
ALTER TABLE users ADD COLUMN login_requested_at timestamptz, ADD COLUMN login_requested_by uuid, ADD COLUMN role_pending boolean NOT NULL DEFAULT false,
    ADD FOREIGN KEY (tenant_id, login_requested_by) REFERENCES users (tenant_id, id);
