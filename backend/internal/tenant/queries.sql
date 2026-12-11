-- name: List :many
SELECT * FROM tenants WHERE status <> 'deleted' ORDER BY name, slug;

-- name: LastEvents :many
SELECT DISTINCT ON (tenant_id) * FROM tenant_status_events ORDER BY tenant_id, at DESC, id;

-- name: LastEvent :many
SELECT * FROM tenant_status_events WHERE tenant_id = $1 ORDER BY at DESC, id LIMIT 1;

-- name: BySlug :one
SELECT * FROM tenants WHERE slug = $1;

-- name: Lock :one
SELECT * FROM tenants WHERE id = $1 AND status <> 'deleted' FOR UPDATE;

-- name: Reserved :one
SELECT EXISTS (SELECT 1 FROM reserved_slugs WHERE slug = $1);

-- name: Create :one
INSERT INTO tenants (slug, name) VALUES ($1, $2) ON CONFLICT (slug) DO NOTHING RETURNING *;

-- name: Update :one
UPDATE tenants SET slug = $2, name = $3, updated_at = now() WHERE id = $1 RETURNING *;

-- name: SetStatus :one
UPDATE tenants SET status = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- name: AddEvent :exec
INSERT INTO tenant_status_events (tenant_id, from_status, to_status, reason, note, by_user, by_name, at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: Get :one
SELECT * FROM tenants WHERE id = $1 AND status <> 'deleted';

-- name: Categories :many
SELECT * FROM categories WHERE active ORDER BY code;
