-- name: Categories :many
SELECT * FROM item_categories WHERE tenant_id = current_tenant_id() ORDER BY lower(name);

-- name: AddCategory :one
INSERT INTO item_categories (tenant_id, name) VALUES (current_tenant_id(), $1) RETURNING *;

-- name: List :many
SELECT * FROM items
WHERE tenant_id = current_tenant_id()
  AND (@q::text = '' OR strpos(search, @q::text) > 0)
  AND (@kind::text = '' OR kind = @kind::text)
  AND (@rx::text = '' OR (@rx::text = 'rx' AND schedule IN ('g', 'h', 'h1', 'x')) OR (@rx::text = 'otc' AND schedule = 'otc'))
  AND (@status::text = 'all' OR active = (@status::text = 'active'))
ORDER BY name, code LIMIT @lim;

-- name: Counts :one
SELECT count(*) FILTER (WHERE active) AS active,
       count(*) FILTER (WHERE active AND kind = 'medicine') AS medicines,
       count(*) FILTER (WHERE active AND schedule IN ('g', 'h', 'h1', 'x')) AS rx,
       count(*) FILTER (WHERE NOT active) AS inactive
FROM items WHERE tenant_id = current_tenant_id();

-- name: Item :one
SELECT * FROM items WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockItem :one
SELECT * FROM items WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: ByCode :one
SELECT * FROM items WHERE tenant_id = current_tenant_id() AND code = $1 FOR UPDATE;

-- name: ByClientKey :one
SELECT * FROM items WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddItem :one
INSERT INTO items (tenant_id, code, name, kind, generic, manufacturer, form, strength, hsn, gst_bp, schedule, barcode, base_unit,
                   batch_tracked, chargeable, category_id, search, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18) RETURNING *;

-- name: EditItem :one
UPDATE items SET code = $2, name = $3, kind = $4, generic = $5, manufacturer = $6, form = $7, strength = $8, hsn = $9, gst_bp = $10,
    schedule = $11, barcode = $12, base_unit = $13, batch_tracked = $14, chargeable = $15, category_id = $16, search = $17,
    version = version + 1, updated_at = now()
WHERE tenant_id = current_tenant_id() AND id = $1 RETURNING *;

-- name: SetActive :exec
UPDATE items SET active = $2, version = version + 1, updated_at = now() WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Units :many
SELECT * FROM item_units WHERE tenant_id = current_tenant_id() AND item_id = ANY(@ids::uuid[]) ORDER BY item_id, per_base;

-- name: DropUnits :exec
DELETE FROM item_units WHERE tenant_id = current_tenant_id() AND item_id = $1;

-- name: AddUnit :exec
INSERT INTO item_units (tenant_id, item_id, name, per_base) VALUES (current_tenant_id(), $1, $2, $3);

-- name: ActiveCount :one
SELECT count(*) FROM items WHERE tenant_id = current_tenant_id() AND active;

-- name: WorthAt :one
-- What the stock at a branch cost, before GST.
SELECT coalesce(sum(b.qty * c.cost_e4 / 10000.0), 0)::bigint AS paise, count(DISTINCT b.item_id) AS items
FROM stock_balances b
JOIN stock_locations l ON l.tenant_id = b.tenant_id AND l.id = b.location_id
JOIN stock_batches c ON c.tenant_id = b.tenant_id AND c.id = b.batch_id
WHERE b.tenant_id = current_tenant_id() AND b.qty > 0 AND l.branch_id = $1;
