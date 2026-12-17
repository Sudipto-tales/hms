-- name: SignIn :one
INSERT INTO portal_accounts (tenant_id, phone, created_at, last_sign_in_at) VALUES (current_tenant_id(), $1, @at, @at)
ON CONFLICT (tenant_id, phone) DO UPDATE SET last_sign_in_at = EXCLUDED.last_sign_in_at
RETURNING *;

-- name: AddSession :one
INSERT INTO portal_sessions (tenant_id, account_id, started_at, ip, user_agent) VALUES (current_tenant_id(), $1, $2, $3, $4) RETURNING id;

-- name: SessionAccount :one
SELECT a.* FROM portal_sessions s JOIN portal_accounts a ON a.tenant_id = s.tenant_id AND a.id = s.account_id
WHERE s.tenant_id = current_tenant_id() AND s.id = $1 AND s.ended_at IS NULL;

-- name: EndSession :exec
UPDATE portal_sessions SET ended_at = $2 WHERE tenant_id = current_tenant_id() AND id = $1 AND ended_at IS NULL;

-- name: LockAccount :exec
SELECT 1 FROM portal_accounts WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: LinksOf :many
SELECT * FROM portal_links WHERE tenant_id = current_tenant_id() AND account_id = $1 ORDER BY requested_at DESC LIMIT 100;

-- name: Approved :many
SELECT * FROM portal_links WHERE tenant_id = current_tenant_id() AND account_id = $1 AND status = 'approved' ORDER BY decided_at;

-- name: AskLink :one
INSERT INTO portal_links (tenant_id, account_id, mrn, relation, requested_at) VALUES (current_tenant_id(), $1, $2, $3, $4) RETURNING *;

-- name: LockLink :one
SELECT * FROM portal_links WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: Decide :exec
UPDATE portal_links SET status = $2, patient_id = $3, reason = $4, decided_by = $5, decided_at = $6 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Requests :many
SELECT l.*, a.phone FROM portal_links l JOIN portal_accounts a ON a.tenant_id = l.tenant_id AND a.id = l.account_id
WHERE l.tenant_id = current_tenant_id() AND l.status = $1 ORDER BY l.requested_at DESC LIMIT 200;

-- name: AccountByID :one
SELECT * FROM portal_accounts WHERE tenant_id = current_tenant_id() AND id = $1;
