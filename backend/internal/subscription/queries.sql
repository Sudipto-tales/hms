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
SELECT * FROM platform_invoices WHERE tenant_id = $1 AND period_start = $2 AND status <> 'cancelled' AND kind = 'renewal';

-- name: AddInvoice :one
INSERT INTO platform_invoices (tenant_id, number, issued_at, due_at, period_start, period_end, seller, buyer, place_of_supply,
    taxable_paise, cgst_paise, sgst_paise, igst_paise, round_off_paise, total_paise, by_user, by_name, kind)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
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

-- Receiving accounts

-- name: Accounts :many
SELECT * FROM payment_accounts ORDER BY is_default DESC, active DESC, created_at, id;

-- name: Account :one
SELECT * FROM payment_accounts WHERE id = $1;

-- name: AddAccount :one
INSERT INTO payment_accounts (id, kind, label, masked, details, key_id, is_default, by_user, by_name)
VALUES ($1, $2, $3, $4, $5, $6, NOT EXISTS (SELECT FROM payment_accounts WHERE is_default), $7, $8)
RETURNING *;

-- name: ClearDefault :exec
UPDATE payment_accounts SET is_default = false, updated_at = now() WHERE is_default;

-- name: MakeDefault :execrows
UPDATE payment_accounts SET is_default = true, updated_at = now() WHERE id = $1 AND active;

-- name: SetAccountActive :execrows
UPDATE payment_accounts SET active = $2, updated_at = now() WHERE id = $1 AND NOT is_default;

-- name: LockAccounts :exec
LOCK TABLE payment_accounts IN SHARE ROW EXCLUSIVE MODE;

-- name: Rules :one
SELECT * FROM payment_rules;

-- name: SetRules :exec
UPDATE payment_rules SET maker_checker = $1, by_name = $2, updated_at = now();

-- Payments

-- name: AddSubmission :one
INSERT INTO payment_submissions (tenant_id, invoice_id, source, method, utr, amount_paise, paid_on, account_id, by_user, by_name, submitted_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: SetProof :execrows
UPDATE payment_submissions SET proof_key = $3 WHERE tenant_id = $1 AND id = $2 AND proof_key IS NULL AND status = 'pending';

-- name: Submission :one
SELECT * FROM payment_submissions WHERE tenant_id = $1 AND id = $2;

-- name: SubmissionByID :one
SELECT * FROM payment_submissions WHERE id = $1;

-- name: LockSubmission :one
SELECT * FROM payment_submissions WHERE id = $1 FOR UPDATE;

-- name: Submissions :many
SELECT * FROM payment_submissions ORDER BY submitted_at DESC, number DESC LIMIT 500;

-- name: TenantSubmissions :many
SELECT * FROM payment_submissions WHERE tenant_id = $1 ORDER BY submitted_at DESC, number DESC LIMIT 100;

-- name: SameUTR :many
SELECT id, tenant_id, utr, status FROM payment_submissions WHERE utr = ANY(sqlc.arg(utrs)::text[]) AND status <> 'rejected';

-- name: ToApproval :exec
UPDATE payment_submissions SET status = 'approval', received_paise = $2, credited_on = $3, account_id = $4,
    verified_by = $5, verified_name = $6, verified_at = $7
WHERE id = $1 AND status = 'pending';

-- name: BackToPending :exec
UPDATE payment_submissions SET status = 'pending', received_paise = NULL, credited_on = NULL,
    verified_by = NULL, verified_name = NULL, verified_at = NULL
WHERE id = $1 AND status = 'approval';

-- name: Apply :exec
UPDATE payment_submissions SET status = $2, received_paise = $3, credited_on = $4, account_id = $5,
    verified_by = $6, verified_name = $7, verified_at = $8, approved_by = $9, approved_name = $10,
    receipt_number = $11, decided_by_name = $12, decided_at = $13
WHERE id = $1 AND status IN ('pending', 'approval');

-- name: Reject :exec
UPDATE payment_submissions SET status = 'rejected', reject_reason = $2, decided_by_name = $3, decided_at = $4
WHERE id = $1 AND status = 'pending';

-- name: SetReceiptPDF :execrows
UPDATE payment_submissions SET pdf_key = $3 WHERE tenant_id = $1 AND id = $2 AND pdf_key IS NULL AND receipt_number IS NOT NULL;

-- name: LockInvoice :one
SELECT * FROM platform_invoices WHERE tenant_id = $1 AND id = $2 FOR UPDATE;

-- name: SetInvoicePaid :exec
UPDATE platform_invoices SET status = $3, paid_paise = $4 WHERE tenant_id = $1 AND id = $2;

-- name: OpenInvoices :many
SELECT * FROM platform_invoices WHERE tenant_id = $1 AND status IN ('issued', 'partially_paid') ORDER BY issued_at, number;

-- name: CreditBalance :one
SELECT COALESCE(sum(amount_paise), 0)::bigint FROM tenant_credits WHERE tenant_id = $1;

-- name: AddCredit :exec
INSERT INTO tenant_credits (tenant_id, amount_paise, submission_id, note, at) VALUES ($1, $2, $3, $4, $5);

-- Second approvals

-- name: AddApproval :one
INSERT INTO payment_approvals (tenant_id, kind, submission_id, renews_at, reason, requested_by, requested_name, requested_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: OpenApprovals :many
SELECT * FROM payment_approvals WHERE status = 'pending' ORDER BY requested_at;

-- name: LockApproval :one
SELECT * FROM payment_approvals WHERE id = $1 FOR UPDATE;

-- name: DecideApproval :exec
UPDATE payment_approvals SET status = $2, decided_by = $3, decided_name = $4, decided_at = $5 WHERE id = $1 AND status = 'pending';

-- name: InvoicesByID :many
SELECT * FROM platform_invoices WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: PendingChange :one
SELECT * FROM plan_changes WHERE tenant_id = $1 AND status = 'pending';

-- name: LockPendingChange :one
SELECT * FROM plan_changes WHERE tenant_id = $1 AND status = 'pending' FOR UPDATE;

-- name: AddChange :one
INSERT INTO plan_changes (tenant_id, kind, from_version_id, to_version_id, from_cycle, to_cycle, from_name, to_name,
    upgrade_invoice_id, source, by_user, by_name, requested_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING *;

-- name: LinkRenewal :exec
UPDATE plan_changes SET renewal_invoice_id = $2 WHERE id = $1 AND status = 'pending';

-- name: DecideChange :exec
UPDATE plan_changes SET status = $2, decided_at = $3, note = $4 WHERE id = $1 AND status = 'pending';

-- name: ChangeForInvoice :one
SELECT * FROM plan_changes WHERE tenant_id = $1 AND status = 'pending' AND (upgrade_invoice_id = $2 OR renewal_invoice_id = $2) FOR UPDATE;
