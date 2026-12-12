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
INSERT INTO tenants (slug, name, category, status, city, state, gstin, address) VALUES ($1, $2, $3, 'provisioning', $4, $5, $6, $7)
ON CONFLICT (slug) DO NOTHING RETURNING *;

-- name: Update :one
UPDATE tenants SET slug = $2, name = $3, city = $4, state = $5, gstin = $6, address = $7, updated_at = now() WHERE id = $1 RETURNING *;

-- name: SetStatus :one
UPDATE tenants SET status = $2, updated_at = now() WHERE id = $1 RETURNING *;

-- name: AddEvent :exec
INSERT INTO tenant_status_events (tenant_id, from_status, to_status, reason, note, by_user, by_name, at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: Get :one
SELECT * FROM tenants WHERE id = $1 AND status <> 'deleted';

-- name: Categories :many
SELECT * FROM categories WHERE active ORDER BY code;

-- name: Events :many
SELECT * FROM tenant_status_events WHERE tenant_id = $1 ORDER BY at DESC, id;

-- name: Opened :execrows
UPDATE tenants SET status = 'setup', updated_at = now() WHERE id = $1 AND status = 'provisioning';

-- name: AddBranch :exec
INSERT INTO branches (tenant_id, name, main) VALUES ($1, $2, NOT EXISTS (SELECT 1 FROM branches WHERE tenant_id = $1))
ON CONFLICT (tenant_id, name) DO NOTHING;

-- name: CountBranches :one
SELECT count(*) FROM branches WHERE tenant_id = $1 AND status = 'active';

-- name: AddDepartments :exec
INSERT INTO departments (tenant_id, branch_id, name)
SELECT b.tenant_id, b.id, unnest(sqlc.arg(names)::text[]) FROM branches b WHERE b.tenant_id = $1 AND b.name = sqlc.arg(branch)
ON CONFLICT (tenant_id, branch_id, name) DO NOTHING;

-- name: Theme :one
SELECT * FROM tenant_themes WHERE tenant_id = $1;

-- name: Themes :many
SELECT * FROM tenant_themes;

-- name: LockTheme :one
SELECT * FROM tenant_themes WHERE tenant_id = $1 FOR UPDATE;

-- name: StartTheme :exec
INSERT INTO tenant_themes (tenant_id, display_name, primary_color, accent_color, updated_by) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id) DO NOTHING;

-- name: SaveTheme :exec
INSERT INTO tenant_themes (tenant_id, display_name, primary_color, accent_color, updated_by) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id) DO UPDATE SET display_name = excluded.display_name, primary_color = excluded.primary_color,
    accent_color = excluded.accent_color, updated_by = excluded.updated_by, updated_at = now();

-- name: SetImages :exec
UPDATE tenant_themes SET logo_key = $2, favicon_key = $3, background_key = $4, updated_by = $5, updated_at = now() WHERE tenant_id = $1;

-- name: Notes :many
SELECT * FROM tenant_notes WHERE tenant_id = $1 ORDER BY at DESC, id;

-- name: AddNote :one
INSERT INTO tenant_notes (tenant_id, text, by_user, by_name) VALUES ($1, $2, $3, $4) RETURNING *;

-- name: Branches :many
SELECT id, name, area, main, status FROM branches WHERE tenant_id = $1 ORDER BY main DESC, created_at, id;

-- name: NewBranch :one
INSERT INTO branches (tenant_id, name, area) VALUES ($1, $2, $3) ON CONFLICT (tenant_id, name) DO NOTHING RETURNING id;

-- name: EditBranch :one
UPDATE branches SET name = $3, area = $4, status = $5, updated_at = now()
WHERE tenant_id = $1 AND id = $2 AND NOT (main AND $5 <> 'active') -- the main branch stays open
RETURNING id;

-- name: BranchNameTaken :one
SELECT EXISTS (SELECT 1 FROM branches WHERE tenant_id = $1 AND name = $2 AND id <> $3);

-- name: Departments :many
SELECT d.id, d.branch_id, d.name, d.location, d.clinical, d.head_user_id, d.status FROM departments d
WHERE d.tenant_id = $1 AND (sqlc.narg(branch)::uuid IS NULL OR d.branch_id = sqlc.narg(branch)) ORDER BY d.name, d.id;

-- name: NewDepartment :one
INSERT INTO departments (tenant_id, branch_id, name, location, clinical, head_user_id) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, branch_id, name) DO NOTHING RETURNING id;

-- name: DepartmentTaken :one
SELECT EXISTS (SELECT 1 FROM departments WHERE tenant_id = $1 AND branch_id = $2 AND lower(name) = lower(sqlc.arg(name)) AND id <> $3);

-- name: EditDepartment :one
UPDATE departments SET name = $3, location = $4, clinical = $5, head_user_id = $6, status = $7, updated_at = now()
WHERE tenant_id = $1 AND id = $2 RETURNING branch_id;

-- name: SetBuyer :execrows
UPDATE tenants SET gstin = sqlc.narg(gstin), state = $2, city = $3, address = $4, updated_at = now() WHERE id = $1;
