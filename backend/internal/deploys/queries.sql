-- name: Record :exec
INSERT INTO deployments (service, version, commit, env, schema_version, migration, host, deployed_by, started_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: Latest :many
SELECT DISTINCT ON (service) * FROM deployments ORDER BY service, started_at DESC;

-- name: Releases :many
SELECT version, commit, env, min(started_at)::timestamptz AS first_at, max(started_at)::timestamptz AS last_at,
    (array_agg(deployed_by ORDER BY started_at))[1]::text AS deployed_by,
    (array_agg(migration ORDER BY started_at DESC))[1]::text AS migration,
    count(*)::integer AS starts
FROM deployments GROUP BY version, commit, env ORDER BY max(started_at) DESC LIMIT 50;
