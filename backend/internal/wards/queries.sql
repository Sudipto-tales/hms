-- name: Wards :many
SELECT * FROM wards WHERE tenant_id = current_tenant_id() AND branch_id = $1 ORDER BY active DESC, name;

-- name: Ward :one
SELECT * FROM wards WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockWard :one
SELECT * FROM wards WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: AddWard :one
INSERT INTO wards (tenant_id, branch_id, name, kind, floor, tariff_id) VALUES (current_tenant_id(), $1, $2, $3, $4, $5) RETURNING id;

-- name: EditWard :exec
UPDATE wards SET name = $2, kind = $3, floor = $4, tariff_id = $5, updated_at = now() WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: SetWardActive :exec
UPDATE wards SET active = $2, updated_at = now() WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Beds :many
SELECT * FROM beds WHERE tenant_id = current_tenant_id() AND branch_id = $1 ORDER BY ward_id, length(code), code;

-- name: BedsOfWard :many
SELECT * FROM beds WHERE tenant_id = current_tenant_id() AND ward_id = $1 FOR UPDATE;

-- name: LockBed :one
SELECT * FROM beds WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: CodesTaken :many
SELECT code FROM beds WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND code = ANY(@codes::text[]);

-- name: AddBed :exec
INSERT INTO beds (tenant_id, branch_id, ward_id, code) VALUES (current_tenant_id(), $1, $2, $3);

-- name: SetBed :exec
UPDATE beds SET status = $2, block_reason = $3, active = $4, updated_at = now() WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: ActiveBedCount :one
SELECT count(*) FROM beds WHERE tenant_id = current_tenant_id() AND active;

-- name: LockBedInfo :one
SELECT b.id, b.branch_id, b.ward_id, b.code, b.status, b.active, w.name AS ward_name, w.kind AS ward_kind, w.tariff_id, w.active AS ward_active
FROM beds b JOIN wards w ON w.tenant_id = b.tenant_id AND w.id = b.ward_id
WHERE b.tenant_id = current_tenant_id() AND b.id = $1 FOR UPDATE OF b;

-- name: BedsInfo :many
SELECT b.id, b.branch_id, b.ward_id, b.code, b.status, b.active, w.name AS ward_name, w.kind AS ward_kind, w.tariff_id, w.active AS ward_active
FROM beds b JOIN wards w ON w.tenant_id = b.tenant_id AND w.id = b.ward_id
WHERE b.tenant_id = current_tenant_id() AND b.id = ANY(@ids::uuid[]);

-- name: SetBedStatus :exec
UPDATE beds SET status = $2, block_reason = '', updated_at = now() WHERE tenant_id = current_tenant_id() AND id = $1;
