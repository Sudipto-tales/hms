-- name: Add :many
-- One row per active person. A waiting notice of the same kind and page, with once set, is enough.
INSERT INTO user_notifications (tenant_id, user_id, kind, params, link, created_at)
SELECT current_tenant_id(), u.id, sqlc.arg(kind), sqlc.arg(params), sqlc.arg(link), sqlc.arg(at)
FROM users u
WHERE u.tenant_id = current_tenant_id() AND u.id = ANY(sqlc.arg(users)::uuid[]) AND u.status = 'active'
  AND NOT (sqlc.arg(once)::boolean AND EXISTS (SELECT 1 FROM user_notifications n WHERE n.tenant_id = u.tenant_id AND n.user_id = u.id
      AND n.kind = sqlc.arg(kind) AND n.link = sqlc.arg(link) AND n.read_at IS NULL))
RETURNING user_id;

-- name: DropOld :exec
DELETE FROM user_notifications WHERE tenant_id = current_tenant_id() AND user_id = ANY(sqlc.arg(users)::uuid[]) AND created_at < sqlc.arg(before);

-- name: Latest :many
SELECT * FROM user_notifications WHERE tenant_id = current_tenant_id() AND user_id = $1 ORDER BY created_at DESC, id LIMIT 50;

-- name: Unread :one
SELECT count(*) FROM user_notifications WHERE tenant_id = current_tenant_id() AND user_id = $1 AND read_at IS NULL;

-- name: MarkRead :exec
UPDATE user_notifications SET read_at = sqlc.arg(at)
WHERE tenant_id = current_tenant_id() AND user_id = $1 AND read_at IS NULL AND (sqlc.narg(id)::uuid IS NULL OR id = sqlc.narg(id));

-- name: Prefs :one
SELECT * FROM user_preferences WHERE tenant_id = current_tenant_id() AND user_id = $1;

-- name: SavePrefs :exec
INSERT INTO user_preferences (tenant_id, user_id, lang, storage, folder, toured) VALUES (current_tenant_id(), $1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, user_id) DO UPDATE SET lang = EXCLUDED.lang, storage = EXCLUDED.storage, folder = EXCLUDED.folder, toured = EXCLUDED.toured;
