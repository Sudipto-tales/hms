-- name: Providers :many
SELECT * FROM channel_providers ORDER BY sort;

-- name: Provider :one
SELECT * FROM channel_providers WHERE key = $1;

-- name: Channels :many
SELECT * FROM tenant_channels WHERE tenant_id = $1 ORDER BY channel, label;

-- name: Channel :one
SELECT * FROM tenant_channels WHERE tenant_id = $1 AND id = $2;

-- name: AddChannel :one
INSERT INTO tenant_channels (id, tenant_id, channel, provider, label, settings, secrets, key_id, hints)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (tenant_id, channel, label) DO NOTHING
RETURNING *;

-- name: ChangeChannel :one
UPDATE tenant_channels SET label = $3, settings = $4, secrets = $5, key_id = $6, hints = $7,
    status = 'unverified', last_error = '', updated_at = now()
WHERE tenant_id = $1 AND id = $2 RETURNING *;

-- name: LabelTaken :one
SELECT EXISTS (SELECT 1 FROM tenant_channels WHERE tenant_id = $1 AND channel = $2 AND label = $3 AND id <> $4);

-- name: RemoveChannel :execrows
DELETE FROM tenant_channels WHERE tenant_id = $1 AND id = $2;

-- name: ChannelRouted :one
SELECT EXISTS (SELECT 1 FROM tenant_routing WHERE tenant_id = $1 AND $2::uuid IN (primary_id, fallback_id));

-- name: Tested :exec
UPDATE tenant_channels SET status = @status, last_error = @error, last_tested_at = now() WHERE tenant_id = @tenant_id AND id = @id;

-- name: Worked :exec
UPDATE tenant_channels SET status = 'verified', last_error = '' WHERE tenant_id = $1 AND id = $2 AND status = 'failing';

-- name: Failing :exec
UPDATE tenant_channels SET status = 'failing', last_error = $3 WHERE tenant_id = $1 AND id = $2;

-- name: Routes :many
SELECT * FROM tenant_routing WHERE tenant_id = $1 ORDER BY purpose;

-- name: Route :one
SELECT * FROM tenant_routing WHERE tenant_id = $1 AND purpose = $2;

-- name: ClearRoutes :exec
DELETE FROM tenant_routing WHERE tenant_id = $1;

-- name: AddRoute :exec
INSERT INTO tenant_routing (tenant_id, purpose, primary_id, fallback_id) VALUES ($1, $2, $3, $4);

-- name: Templates :many
SELECT * FROM notification_templates WHERE tenant_id = $1 ORDER BY key, channel;

-- name: Template :one
SELECT * FROM notification_templates WHERE tenant_id = $1 AND key = $2 AND channel = $3;

-- name: AddTemplate :one
INSERT INTO notification_templates (tenant_id, key, channel, subject, body, ref, language, approved)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (tenant_id, key, channel) DO NOTHING
RETURNING *;

-- name: ChangeTemplate :one
UPDATE notification_templates SET subject = $3, body = $4, ref = $5, language = $6, approved = $7, updated_at = now()
WHERE tenant_id = $1 AND id = $2 RETURNING *;

-- name: RemoveTemplate :one
DELETE FROM notification_templates WHERE tenant_id = $1 AND id = $2 RETURNING *;

-- name: Log :one
INSERT INTO notification_log (tenant_id, purpose, template, email, phone, shown_to, data)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id, at;

-- name: Queued :one
SELECT * FROM notification_log WHERE id = $1 AND at = $2 FOR UPDATE;

-- name: Tried :exec
UPDATE notification_log SET attempts = @attempts, on_fallback = @on_fallback, error = @error, channel_id = @channel_id,
    provider = @provider, updated_at = now()
WHERE id = @id AND at = @at;

-- name: Finished :exec
UPDATE notification_log SET status = @status, error = @error, channel_id = @channel_id, provider = @provider,
    provider_ref = @provider_ref, attempts = @attempts, email = '', phone = '', data = '{}', updated_at = now()
WHERE id = @id AND at = @at;

-- name: Messages :many
SELECT l.id, l.at, l.purpose, l.template, l.shown_to, l.status, l.provider, l.attempts, l.on_fallback, l.error,
    coalesce(c.label, '')::text AS label, coalesce(c.channel, '')::text AS channel
FROM notification_log l LEFT JOIN tenant_channels c ON c.id = l.channel_id
WHERE l.tenant_id = $1 ORDER BY l.at DESC LIMIT 50;

-- name: Partitions :one
SELECT notification_log_partitions(3)::integer;

-- name: ChannelHealth :many
SELECT tenant_id, count(*) FILTER (WHERE status = 'verified')::integer AS verified,
    count(*) FILTER (WHERE status = 'failing')::integer AS failing, count(*)::integer AS total
FROM tenant_channels GROUP BY tenant_id;

-- name: Deliveries :one
SELECT count(*) FILTER (WHERE status = 'sent')::integer AS sent, count(*) FILTER (WHERE status = 'failed')::integer AS failed
FROM notification_log WHERE at > sqlc.arg(since)::timestamptz;
