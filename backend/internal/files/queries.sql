-- name: Add :exec
INSERT INTO files (tenant_id, key, type, size, sha256, uploaded_by) VALUES ($1, $2, $3, $4, $5, $6);

-- name: Drop :exec
DELETE FROM files WHERE tenant_id = $1 AND key = $2;

-- name: Used :one
SELECT coalesce(sum(size), 0)::bigint FROM files WHERE tenant_id = $1;
