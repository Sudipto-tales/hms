-- name: Template :one
SELECT content FROM seed_templates WHERE category = $1 ORDER BY version DESC LIMIT 1;

-- name: Start :exec
INSERT INTO provisioning_runs (tenant_id, input, by_user, by_name) VALUES ($1, $2, $3, $4);

-- name: Run :one
SELECT * FROM provisioning_runs WHERE tenant_id = $1;

-- name: StepDone :exec
UPDATE provisioning_runs SET done = array_append(done, sqlc.arg(step)::text), updated_at = now()
WHERE tenant_id = $1 AND NOT sqlc.arg(step)::text = ANY(done);

-- name: Finish :exec
UPDATE provisioning_runs SET status = 'done', error = '', input = '{}', updated_at = now() WHERE tenant_id = $1;

-- name: Fail :exec
UPDATE provisioning_runs SET status = 'failed', error = $2, updated_at = now() WHERE tenant_id = $1 AND status <> 'done';

-- name: Working :exec
UPDATE provisioning_runs SET status = 'running', error = '', updated_at = now() WHERE tenant_id = $1 AND status <> 'done';

-- name: Again :execrows
UPDATE provisioning_runs SET status = 'running', error = '', updated_at = now()
WHERE tenant_id = $1 AND (status = 'failed' OR (status = 'running' AND updated_at < now() - interval '1 minute'));

-- name: FailedRuns :many
SELECT tenant_id FROM provisioning_runs WHERE status = 'failed';
