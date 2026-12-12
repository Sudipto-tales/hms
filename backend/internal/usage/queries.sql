-- name: SaveDay :exec
INSERT INTO usage_daily (tenant_id, day, module, actions, last_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, day, module) DO UPDATE SET actions = excluded.actions, last_at = excluded.last_at;

-- name: Features :many
SELECT module, sum(actions)::bigint AS actions, max(last_at)::timestamptz AS last_at FROM usage_daily
WHERE tenant_id = $1 AND day >= sqlc.arg(since)::date GROUP BY module ORDER BY module;

-- name: SaveSnapshot :exec
INSERT INTO usage_snapshots (tenant_id, day, files_bytes, db_bytes) VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id, day) DO UPDATE SET files_bytes = excluded.files_bytes, db_bytes = excluded.db_bytes;

-- name: LastSnapshot :one
SELECT * FROM usage_snapshots WHERE tenant_id = $1 ORDER BY day DESC LIMIT 1;

-- name: EstimateDB :one
SELECT tenant_db_estimate($1)::bigint;

-- name: OneAtATime :exec
SELECT pg_advisory_xact_lock(hashtext(sqlc.arg(key)::text));
