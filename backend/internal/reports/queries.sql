-- name: State :one
SELECT * FROM report_state WHERE tenant_id = current_tenant_id();

-- name: SetState :exec
INSERT INTO report_state (tenant_id, built_to, built_at) VALUES (current_tenant_id(), $1, $2)
ON CONFLICT (tenant_id) DO UPDATE SET built_to = EXCLUDED.built_to, built_at = EXCLUDED.built_at;

-- name: HoldBuild :exec
SELECT pg_advisory_xact_lock(hashtextextended('reports:' || current_tenant_id()::text, 0));

-- name: DropFrom :exec
DELETE FROM report_days WHERE tenant_id = current_tenant_id() AND day >= $1;

-- name: AddDays :exec
INSERT INTO report_days (tenant_id, branch_id, day, kind, key, paise, count)
SELECT current_tenant_id(), unnest(sqlc.arg(branches)::uuid[]), unnest(sqlc.arg(days)::date[]), unnest(sqlc.arg(kinds)::text[]), unnest(sqlc.arg(keys)::text[]),
       unnest(sqlc.arg(paise)::bigint[]), unnest(sqlc.arg(counts)::bigint[]);

-- name: Days :many
SELECT day, kind, key, paise, count FROM report_days
WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND day >= sqlc.arg(from_day)::date AND day <= sqlc.arg(to_day)::date;
