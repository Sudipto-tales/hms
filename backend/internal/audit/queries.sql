-- name: LockHead :one
SELECT seq, hash FROM platform_audit_head FOR UPDATE;

-- name: ReadHead :one
SELECT seq, hash FROM platform_audit_head;

-- name: MoveHead :exec
UPDATE platform_audit_head SET seq = $1, hash = $2;

-- name: Insert :exec
INSERT INTO platform_audit_log (seq, at, user_id, action, target_type, target_id, ip, user_agent, details, hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: After :many
SELECT * FROM platform_audit_log WHERE seq > $1 ORDER BY seq LIMIT 1000;

-- name: Seen :one
SELECT EXISTS (SELECT 1 FROM platform_audit_log
    WHERE user_id = sqlc.arg(user_id)::uuid AND action = $1 AND ip = $2 AND user_agent = $3);

-- name: Partitions :one
SELECT platform_audit_partitions(3)::integer;

-- name: StartTenant :exec
INSERT INTO tenant_audit_head (tenant_id, seq, hash) VALUES ($1, 0, $2) ON CONFLICT DO NOTHING;

-- name: LockTenantHead :one
SELECT seq, hash FROM tenant_audit_head WHERE tenant_id = $1 FOR UPDATE;

-- name: TenantHeads :many
SELECT * FROM tenant_audit_head ORDER BY tenant_id;

-- name: MoveTenantHead :exec
UPDATE tenant_audit_head SET seq = $2, hash = $3 WHERE tenant_id = $1;

-- name: InsertTenant :exec
INSERT INTO tenant_audit_log (tenant_id, seq, at, user_id, action, target_type, target_id, ip, user_agent, details, hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: TenantAfter :many
SELECT * FROM tenant_audit_log WHERE tenant_id = $1 AND seq > $2 ORDER BY seq LIMIT 1000;

-- name: TenantPartitions :one
SELECT tenant_audit_partitions(3)::integer;

-- name: About :many
SELECT at, user_id, action, details FROM platform_audit_log WHERE target_type = $1 AND target_id = $2 ORDER BY seq DESC LIMIT 100;

-- With custom plans (CustomPlans), the empty filters fold away and the indexes above are used.
-- name: CustomPlans :exec
SELECT set_config('plan_cache_mode', 'force_custom_plan', true);

-- name: List :many
SELECT seq, at, user_id, action, target_type, target_id, ip, user_agent, details FROM platform_audit_log
WHERE (sqlc.narg(user_id)::uuid IS NULL OR user_id = sqlc.narg(user_id)::uuid)
  AND (sqlc.narg(action)::text IS NULL OR action LIKE sqlc.narg(action)::text || '%')
  AND (sqlc.narg(target_type)::text IS NULL OR (target_type = sqlc.narg(target_type)::text AND target_id = sqlc.arg(target_id)::text))
  AND at >= sqlc.arg(since)::timestamptz AND at < sqlc.arg(until)::timestamptz
  AND (sqlc.narg(before_at)::timestamptz IS NULL OR (at, seq) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_seq)::bigint))
ORDER BY at DESC, seq DESC
LIMIT sqlc.arg(n);

-- name: ListTenant :many
SELECT seq, at, user_id, action, target_type, target_id, ip, user_agent, details FROM tenant_audit_log
WHERE tenant_id = current_tenant_id()
  AND (sqlc.narg(user_id)::uuid IS NULL OR user_id = sqlc.narg(user_id)::uuid)
  AND (sqlc.narg(action)::text IS NULL OR action LIKE sqlc.narg(action)::text || '%')
  AND (sqlc.narg(target_type)::text IS NULL OR (target_type = sqlc.narg(target_type)::text AND target_id = sqlc.arg(target_id)::text))
  AND at >= sqlc.arg(since)::timestamptz AND at < sqlc.arg(until)::timestamptz
  AND (sqlc.narg(before_at)::timestamptz IS NULL OR (at, seq) < (sqlc.narg(before_at)::timestamptz, sqlc.arg(before_seq)::bigint))
ORDER BY at DESC, seq DESC
LIMIT sqlc.arg(n);

-- name: FailedSignIns :one
SELECT ((SELECT count(*) FROM platform_audit_log p WHERE p.at > sqlc.arg(since)::timestamptz
        AND p.action IN ('platform.login.failed', 'platform.mfa.failed', 'platform.reauth.failed'))
    + (SELECT count(*) FROM tenant_audit_log t WHERE t.at > sqlc.arg(since)::timestamptz
        AND t.action IN ('login.failed', 'login.code_failed', 'login.answer_failed', 'otp.failed')))::integer;
