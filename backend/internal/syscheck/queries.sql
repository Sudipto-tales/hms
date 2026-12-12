-- name: SyncCheckpoint :exec
INSERT INTO checkpoints (key, grp, name, threshold, every_secs, severity, runbook, retired, synced_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, false, now())
ON CONFLICT (key) DO UPDATE SET grp = excluded.grp, name = excluded.name, threshold = excluded.threshold,
    every_secs = excluded.every_secs, severity = excluded.severity, runbook = excluded.runbook, retired = false, synced_at = now();

-- name: RetireOthers :exec
UPDATE checkpoints SET retired = true WHERE NOT (key = ANY(sqlc.arg(keys)::text[]));

-- name: AddResult :exec
INSERT INTO checkpoint_results (key, at, status, value, detail, took_ms) VALUES ($1, $2, $3, $4, $5, $6);

-- name: Latest :many
SELECT DISTINCT ON (key) key, at, status, value, detail, took_ms FROM checkpoint_results
WHERE at > now() - interval '2 days' ORDER BY key, at DESC;

-- name: History :many
SELECT at, status, value FROM checkpoint_results WHERE key = $1 AND at > sqlc.arg(since)::timestamptz ORDER BY at;

-- name: LastResults :many
SELECT status, at FROM checkpoint_results WHERE key = $1 ORDER BY at DESC LIMIT sqlc.arg(n);

-- name: Partitions :one
SELECT checkpoint_partitions(3, 30)::integer;

-- name: StartJob :one
INSERT INTO job_runs (job, started_at) VALUES ($1, $2) RETURNING id;

-- name: FinishJob :exec
UPDATE job_runs SET finished_at = $2, status = $3, error = $4 WHERE id = $1;

-- name: LastJobs :many
SELECT DISTINCT ON (job) job, started_at, finished_at, status, error FROM job_runs ORDER BY job, started_at DESC;

-- name: LastGoodJob :one
SELECT coalesce(max(finished_at), 'epoch')::timestamptz FROM job_runs WHERE job = $1 AND status = 'ok';

-- name: FirstJob :one
SELECT coalesce(min(started_at), 'epoch')::timestamptz FROM job_runs WHERE job = $1;

-- name: OpenAlert :one
INSERT INTO alerts (key, severity, message, opened_at) VALUES ($1, $2, $3, $4)
ON CONFLICT (key) WHERE status <> 'resolved' DO NOTHING RETURNING id;

-- name: OpenAlertFor :one
SELECT id FROM alerts WHERE key = $1 AND status <> 'resolved';

-- name: LastBad :one
SELECT coalesce(max(at), 'epoch')::timestamptz FROM checkpoint_results WHERE key = $1 AND status <> 'ok';

-- name: CloseAlert :exec
UPDATE alerts SET status = 'resolved', resolved_at = $2 WHERE id = $1 AND status <> 'resolved';

-- name: Alerts :many
SELECT a.id, a.key, c.name, a.severity, a.status, a.message, a.opened_at, a.acked_by, a.acked_at, a.resolved_at, a.resolved_by
FROM alerts a JOIN checkpoints c ON c.key = a.key
WHERE (sqlc.arg(filter)::text = 'all' OR (sqlc.arg(filter) = 'open' AND a.status <> 'resolved') OR (sqlc.arg(filter) = 'resolved' AND a.status = 'resolved'))
ORDER BY a.status = 'resolved', a.severity = 'warning', a.opened_at DESC LIMIT 200;

-- name: AckAlert :one
UPDATE alerts SET status = 'ack', acked_by = $2, acked_at = $3 WHERE id = $1 AND status = 'open' RETURNING key;

-- name: ResolveAlert :one
UPDATE alerts SET status = 'resolved', resolved_by = $2, resolved_at = $3 WHERE id = $1 AND status <> 'resolved' RETURNING key;

-- name: OpenAlerts :one
SELECT count(*)::integer FROM alerts WHERE status <> 'resolved';
