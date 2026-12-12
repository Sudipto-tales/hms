-- name: Plans :many
SELECT * FROM plans ORDER BY category, sort, name;

-- name: Versions :many
SELECT DISTINCT ON (plan_id, published_at IS NULL) * FROM plan_versions
ORDER BY plan_id, published_at IS NULL, version DESC;

-- name: Subscribers :many
SELECT v.plan_id, count(*) AS hospitals FROM tenant_plans t JOIN plan_versions v ON v.id = t.plan_version_id GROUP BY v.plan_id;

-- name: LockPlan :one
SELECT * FROM plans WHERE id = $1 FOR UPDATE;

-- name: AddPlan :one
INSERT INTO plans (category, name) VALUES ($1, $2) ON CONFLICT (category, lower(name)) DO NOTHING RETURNING *;

-- name: UpdatePlan :exec
UPDATE plans SET name = $2, popular = $3, retired = $4 WHERE id = $1;

-- name: DropPlan :exec
DELETE FROM plans WHERE id = $1;

-- name: Draft :one
SELECT * FROM plan_versions WHERE plan_id = $1 AND published_at IS NULL;

-- name: Published :one
SELECT * FROM plan_versions WHERE plan_id = $1 AND published_at IS NOT NULL ORDER BY version DESC LIMIT 1;

-- name: SaveDraft :exec
INSERT INTO plan_versions (plan_id, version, price_month_paise, price_year_paise, max_branches, max_users, storage_gb, modules)
VALUES ($1, (SELECT coalesce(max(version), 0) + 1 FROM plan_versions WHERE plan_id = $1 AND published_at IS NOT NULL), $2, $3, $4, $5, $6, $7)
ON CONFLICT (plan_id) WHERE published_at IS NULL DO UPDATE SET rev = plan_versions.rev + 1,
    price_month_paise = excluded.price_month_paise, price_year_paise = excluded.price_year_paise,
    max_branches = excluded.max_branches, max_users = excluded.max_users, storage_gb = excluded.storage_gb, modules = excluded.modules;

-- name: Publish :exec
UPDATE plan_versions SET published_at = now() WHERE id = $1;

-- name: DropDraft :execrows
DELETE FROM plan_versions WHERE plan_id = $1 AND published_at IS NULL;

-- name: TenantPlan :one
SELECT sqlc.embed(p), sqlc.embed(v), (SELECT max(n.version) FROM plan_versions n WHERE n.plan_id = p.id AND n.published_at IS NOT NULL)::int AS latest,
    t.cycle, t.trial_ends_at
FROM tenant_plans t JOIN plan_versions v ON v.id = t.plan_version_id JOIN plans p ON p.id = v.plan_id WHERE t.tenant_id = $1;

-- name: LockTenantPlan :one
SELECT tenant_id FROM tenant_plans WHERE tenant_id = $1 FOR UPDATE;

-- name: MoveTenant :execrows
INSERT INTO tenant_plans (tenant_id, plan_version_id) VALUES ($1, $2)
ON CONFLICT (tenant_id) DO UPDATE SET plan_version_id = excluded.plan_version_id, changed_at = now()
WHERE tenant_plans.plan_version_id <> excluded.plan_version_id;

-- name: Overrides :many
SELECT * FROM tenant_module_overrides WHERE tenant_id = $1;

-- name: SetOverride :exec
INSERT INTO tenant_module_overrides (tenant_id, module_key, enabled, billed, reason, by_name) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, module_key) DO UPDATE SET enabled = excluded.enabled, billed = excluded.billed,
    reason = excluded.reason, by_name = excluded.by_name, at = now();

-- name: DropOverride :exec
DELETE FROM tenant_module_overrides WHERE tenant_id = $1 AND module_key = $2;

-- name: Pauses :many
SELECT * FROM module_pauses;

-- name: TenantPauses :many
SELECT * FROM tenant_module_pauses ORDER BY at;

-- name: PausedFor :many
SELECT module_key FROM module_pauses UNION SELECT module_key FROM tenant_module_pauses WHERE tenant_id = $1;

-- name: Pause :execrows
INSERT INTO module_pauses (module_key, reason, by_name) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: PauseFor :execrows
INSERT INTO tenant_module_pauses (tenant_id, module_key, reason, by_name) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- name: Resume :execrows
DELETE FROM module_pauses WHERE module_key = $1;

-- name: ResumeFor :execrows
DELETE FROM tenant_module_pauses WHERE tenant_id = $1 AND module_key = $2;

-- name: OneAtATime :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(what)::text, 0));

-- name: SetTerms :exec
UPDATE tenant_plans SET cycle = sqlc.arg(cycle)::text,
    trial_ends_at = CASE WHEN sqlc.arg(trial_days)::int > 0 THEN coalesce(trial_ends_at, now() + make_interval(days => sqlc.arg(trial_days)::int)) END
WHERE tenant_id = $1;

-- name: TenantsWithPlan :many
SELECT tenant_id FROM tenant_plans ORDER BY tenant_id;

-- name: SetCycle :execrows
UPDATE tenant_plans SET cycle = $2, changed_at = now() WHERE tenant_id = $1 AND cycle IS DISTINCT FROM $2;

-- name: Version :one
SELECT sqlc.embed(p), sqlc.embed(v) FROM plan_versions v JOIN plans p ON p.id = v.plan_id WHERE v.id = $1;

-- name: Offers :many
SELECT DISTINCT ON (p.id) sqlc.embed(p), sqlc.embed(v) FROM plans p JOIN plan_versions v ON v.plan_id = p.id
WHERE p.category = $1 AND NOT p.retired AND v.published_at IS NOT NULL
ORDER BY p.id, v.version DESC;
