-- name: NextNo :one
INSERT INTO dept_sequences (tenant_id, kind, last) VALUES (current_tenant_id(), $1, 1)
ON CONFLICT (tenant_id, kind) DO UPDATE SET last = dept_sequences.last + 1
RETURNING last;

-- name: RequestByKey :one
SELECT * FROM item_requests WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddRequest :one
INSERT INTO item_requests (tenant_id, number, place_id, from_id, urgent, note, created_by, created_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: AddRequestLine :exec
INSERT INTO item_request_lines (tenant_id, request_id, position, item_id, qty) VALUES (current_tenant_id(), $1, $2, $3, $4);

-- name: Request :one
SELECT * FROM item_requests WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockRequest :one
SELECT * FROM item_requests WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: Requests :many
-- Every open request, and the closed ones since a day.
SELECT * FROM item_requests WHERE tenant_id = current_tenant_id() AND (place_id = ANY(@places::uuid[]) OR from_id = ANY(@places::uuid[]))
  AND (closed_at IS NULL OR closed_at >= @since)
ORDER BY (closed_at IS NULL) DESC, (urgent AND closed_at IS NULL) DESC, created_at DESC LIMIT 300;

-- name: RequestLines :many
SELECT * FROM item_request_lines WHERE tenant_id = current_tenant_id() AND request_id = ANY(@ids::uuid[]) ORDER BY request_id, position;

-- name: AddIssued :exec
UPDATE item_request_lines SET issued = issued + @qty WHERE tenant_id = current_tenant_id() AND request_id = @request_id AND item_id = @item_id;

-- name: SetRequest :exec
UPDATE item_requests SET status = $2, close_reason = $3, closed_by = $4, closed_at = $5 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: IssueByKey :one
SELECT * FROM item_issues WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddIssue :exec
INSERT INTO item_issues (tenant_id, transfer_id, request_id, client_key) VALUES (current_tenant_id(), $1, $2, $3);

-- name: Issue :one
SELECT * FROM item_issues WHERE tenant_id = current_tenant_id() AND transfer_id = $1;

-- name: IssuesOf :many
SELECT * FROM item_issues WHERE tenant_id = current_tenant_id() AND request_id = ANY(@ids::uuid[]);

-- name: UsageByKey :one
SELECT * FROM item_usages WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddUsage :one
INSERT INTO item_usages (tenant_id, number, place_id, patient_id, note, used_by, used_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7) RETURNING *;

-- name: AddUsageLine :exec
INSERT INTO item_usage_lines (tenant_id, usage_id, position, item_id, batch_id, name, unit, qty, cost_e4, charge_paise)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: LockUsage :one
SELECT * FROM item_usages WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: UsageLines :many
SELECT * FROM item_usage_lines WHERE tenant_id = current_tenant_id() AND usage_id = ANY(@ids::uuid[]) ORDER BY usage_id, position;

-- name: Usages :many
SELECT * FROM item_usages WHERE tenant_id = current_tenant_id() AND place_id = ANY(@places::uuid[])
  AND (sqlc.narg(patient)::uuid IS NULL OR patient_id = sqlc.narg(patient)::uuid)
ORDER BY used_at DESC, id LIMIT 200;

-- name: ReverseUsage :exec
UPDATE item_usages SET reversed_by = $2, reversed_at = $3, reverse_reason = $4 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Report :many
-- What each place used between two moments, reversed uses left out.
SELECT u.place_id, l.item_id, min(l.name)::text AS name, min(l.unit)::text AS unit, sum(l.qty)::bigint AS qty,
       COALESCE(sum(l.qty) FILTER (WHERE u.patient_id IS NOT NULL), 0)::bigint AS on_patients,
       sum(l.qty::numeric * l.cost_e4)::bigint AS cost_e4, sum(l.charge_paise)::bigint AS charged_paise
FROM item_usages u JOIN item_usage_lines l ON l.tenant_id = u.tenant_id AND l.usage_id = u.id
WHERE u.tenant_id = current_tenant_id() AND u.place_id = ANY(@places::uuid[]) AND u.reversed_at IS NULL
  AND u.used_at >= @from_at AND u.used_at < @to_at
GROUP BY u.place_id, l.item_id ORDER BY cost_e4 DESC, name;

-- name: MoveUsages :execrows
UPDATE item_usages SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;
