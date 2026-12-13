-- The hospital's owner: one admin who answers for it and can never be removed (step 04d).
ALTER TABLE users ADD COLUMN owner boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX one_owner ON users (tenant_id) WHERE owner;

-- Each hospital's first admin (the one provisioning made) owns it.
UPDATE users u SET owner = true
FROM (SELECT DISTINCT ON (u2.tenant_id) u2.id FROM users u2
      JOIN user_roles ur ON ur.tenant_id = u2.tenant_id AND ur.user_id = u2.id
      JOIN roles r ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id AND r.system_key = 'admin'
      ORDER BY u2.tenant_id, u2.created_at, u2.id) first
WHERE u.id = first.id;
