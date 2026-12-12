-- name: Settings :one
SELECT * FROM platform_settings;

-- name: SaveSettings :one
INSERT INTO platform_settings (legal_name, gstin, state, address, email, invoice_prefix, by_user, by_name)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (id) DO UPDATE SET legal_name = EXCLUDED.legal_name, gstin = EXCLUDED.gstin, state = EXCLUDED.state,
    address = EXCLUDED.address, email = EXCLUDED.email, invoice_prefix = EXCLUDED.invoice_prefix,
    by_user = EXCLUDED.by_user, by_name = EXCLUDED.by_name, updated_at = now()
RETURNING *;

-- name: Start :one
INSERT INTO subscriptions (tenant_id, status, started_at, renews_at, updated_at) VALUES ($1, $2, $3, $4, $3)
ON CONFLICT (tenant_id) DO NOTHING RETURNING *;

-- name: Get :one
SELECT * FROM subscriptions WHERE tenant_id = $1;

-- name: Lock :one
SELECT * FROM subscriptions WHERE tenant_id = $1 FOR UPDATE;

-- name: Set :exec
UPDATE subscriptions SET status = $2, renews_at = $3, updated_at = $4 WHERE tenant_id = $1;

-- name: All :many
SELECT * FROM subscriptions ORDER BY renews_at, tenant_id;

-- name: AddEvent :exec
INSERT INTO subscription_events (tenant_id, from_status, to_status, event, reason, renews_at, by_user, by_name, at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: Events :many
SELECT * FROM subscription_events WHERE tenant_id = $1 ORDER BY at DESC, id LIMIT 50;

-- name: Notice :execrows
INSERT INTO subscription_notices (tenant_id, renews_at, kind, sent_at) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- Taking the next number locks the series until the transaction ends; a rollback gives it back.
-- name: NextNumber :one
INSERT INTO invoice_sequences (prefix, fy, last) VALUES ($1, $2, 1)
ON CONFLICT (prefix, fy) DO UPDATE SET last = invoice_sequences.last + 1 RETURNING last;

-- name: ForPeriod :one
SELECT * FROM platform_invoices WHERE tenant_id = $1 AND period_start = $2 AND status <> 'cancelled';

-- name: AddInvoice :one
INSERT INTO platform_invoices (tenant_id, number, issued_at, due_at, period_start, period_end, seller, buyer, place_of_supply,
    taxable_paise, cgst_paise, sgst_paise, igst_paise, round_off_paise, total_paise, by_user, by_name)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
RETURNING *;

-- name: AddLine :exec
INSERT INTO platform_invoice_lines (tenant_id, invoice_id, line, description, sac, quantity, unit_paise, amount_paise)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: Invoices :many
SELECT * FROM platform_invoices WHERE tenant_id = $1 ORDER BY issued_at DESC, number DESC;

-- name: Invoice :one
SELECT * FROM platform_invoices WHERE tenant_id = $1 AND id = $2;

-- name: Lines :many
SELECT * FROM platform_invoice_lines WHERE tenant_id = $1 AND invoice_id = $2 ORDER BY line;

-- name: SetPDF :execrows
UPDATE platform_invoices SET pdf_key = $3 WHERE tenant_id = $1 AND id = $2 AND pdf_key IS NULL;

-- name: LatestInvoices :many
SELECT DISTINCT ON (tenant_id) * FROM platform_invoices WHERE status <> 'cancelled' ORDER BY tenant_id, issued_at DESC, number DESC;
