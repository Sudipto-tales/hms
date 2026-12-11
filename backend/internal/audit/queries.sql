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
