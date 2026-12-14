-- name: Profile :one
SELECT legal_name, reg_no, phone, email, address FROM settings_profile WHERE tenant_id = $1;

-- name: SaveProfile :exec
INSERT INTO settings_profile (tenant_id, legal_name, reg_no, phone, email, address, updated_at) VALUES ($1, $2, $3, $4, $5, $6, now())
ON CONFLICT (tenant_id) DO UPDATE SET legal_name = excluded.legal_name, reg_no = excluded.reg_no, phone = excluded.phone,
    email = excluded.email, address = excluded.address, updated_at = now();

-- name: TaxRules :many
SELECT id, service, code, exempt, rate_bp FROM settings_tax_rules WHERE tenant_id = $1 ORDER BY position;

-- name: TaxInUse :many
SELECT DISTINCT r.service FROM settings_tax_rules r JOIN settings_tariffs t ON t.tenant_id = r.tenant_id AND t.tax_rule_id = r.id
WHERE r.tenant_id = $1 AND NOT (r.id = ANY(sqlc.arg(keep)::uuid[]));

-- name: DropTaxRules :exec
DELETE FROM settings_tax_rules WHERE tenant_id = $1 AND NOT (id = ANY(sqlc.arg(keep)::uuid[]));

-- Names are unique, so moving one into another's old name waits until the old rows are renamed.
-- name: ParkTaxRules :exec
UPDATE settings_tax_rules SET service = '~' || id::text WHERE tenant_id = $1;

-- name: AddTaxRule :one
INSERT INTO settings_tax_rules (tenant_id, service, code, exempt, rate_bp, position) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id;

-- name: UpdateTaxRule :execrows
UPDATE settings_tax_rules SET service = $3, code = $4, exempt = $5, rate_bp = $6, position = $7 WHERE tenant_id = $1 AND id = $2;

-- name: Billing :one
SELECT invoice_prefix, rounding, fy_start, tax_reviewed_at FROM settings_billing WHERE tenant_id = $1;

-- name: SaveBilling :exec
INSERT INTO settings_billing (tenant_id, invoice_prefix, rounding, fy_start, tax_reviewed_at) VALUES ($1, $2, $3, $4, now())
ON CONFLICT (tenant_id) DO UPDATE SET invoice_prefix = excluded.invoice_prefix, rounding = excluded.rounding,
    fy_start = excluded.fy_start, tax_reviewed_at = now();

-- name: Hours :many
SELECT service, to_char(opens, 'HH24:MI')::text AS opens, to_char(closes, 'HH24:MI')::text AS closes
FROM settings_hours WHERE tenant_id = $1 AND branch_id = $2;

-- name: SaveHours :exec
INSERT INTO settings_hours (tenant_id, branch_id, service, opens, closes) VALUES ($1, $2, $3, sqlc.arg(opens)::text::time, sqlc.arg(closes)::text::time)
ON CONFLICT (tenant_id, branch_id, service) DO UPDATE SET opens = excluded.opens, closes = excluded.closes;

-- name: Holidays :many
SELECT id, name, day FROM settings_holidays WHERE tenant_id = $1 AND branch_id = $2 ORDER BY day;

-- name: AddHoliday :one
INSERT INTO settings_holidays (tenant_id, branch_id, name, day) VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id, branch_id, day) DO NOTHING RETURNING id;

-- name: DropHoliday :one
DELETE FROM settings_holidays WHERE tenant_id = $1 AND id = $2 RETURNING name;

-- name: Security :one
SELECT idle_minutes, staff_second_check, support_access, password_days FROM settings_security WHERE tenant_id = $1;

-- name: SaveSecurity :exec
INSERT INTO settings_security (tenant_id, idle_minutes, staff_second_check, support_access, password_days, updated_at) VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (tenant_id) DO UPDATE SET idle_minutes = excluded.idle_minutes, staff_second_check = excluded.staff_second_check,
    support_access = excluded.support_access, password_days = excluded.password_days, updated_at = now();

-- One save of the tax list at a time.
-- name: LockTax :exec
SELECT pg_advisory_xact_lock(hashtextextended('settings:tax:' || sqlc.arg(tenant_id)::uuid::text, 0));

-- name: Tariffs :many
SELECT t.id, t.code, t.name, t.department_id, t.tax_rule_id, t.price_paise, t.active, p.price_paise AS branch_paise
FROM settings_tariffs t
LEFT JOIN settings_tariff_prices p ON p.tenant_id = t.tenant_id AND p.tariff_id = t.id AND p.branch_id = sqlc.narg(branch)::uuid
WHERE t.tenant_id = $1 ORDER BY t.code;

-- name: BranchPrices :many
SELECT tariff_id, branch_id, price_paise FROM settings_tariff_prices WHERE tenant_id = $1;

-- name: AddTariff :one
INSERT INTO settings_tariffs (tenant_id, code, name, department_id, tax_rule_id, price_paise, active) VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (tenant_id, code) DO NOTHING RETURNING id;

-- name: EditTariff :execrows
UPDATE settings_tariffs SET name = $3, department_id = $4, tax_rule_id = $5, price_paise = $6, active = $7, updated_at = now()
WHERE tenant_id = $1 AND id = $2;

-- name: UpsertTariff :one
INSERT INTO settings_tariffs (tenant_id, code, name, department_id, tax_rule_id, price_paise, active) VALUES ($1, $2, $3, $4, $5, $6, true)
ON CONFLICT (tenant_id, code) DO UPDATE SET name = excluded.name, department_id = excluded.department_id, tax_rule_id = excluded.tax_rule_id,
    price_paise = excluded.price_paise, active = true, updated_at = now()
RETURNING id;

-- name: TariffCodeTaken :one
SELECT EXISTS (SELECT 1 FROM settings_tariffs WHERE tenant_id = $1 AND code = $2);

-- name: SetBranchPrice :exec
INSERT INTO settings_tariff_prices (tenant_id, tariff_id, branch_id, price_paise) VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id, tariff_id, branch_id) DO UPDATE SET price_paise = excluded.price_paise;

-- name: DropBranchPrice :exec
DELETE FROM settings_tariff_prices WHERE tenant_id = $1 AND tariff_id = $2 AND branch_id = $3;

-- name: TariffExists :one
SELECT EXISTS (SELECT 1 FROM settings_tariffs WHERE tenant_id = $1 AND id = $2);

-- name: PricedTariffs :one
SELECT count(*) FROM settings_tariffs WHERE tenant_id = $1 AND active AND price_paise > 0;

-- name: Account :one
SELECT * FROM settings_account WHERE tenant_id = $1;

-- name: SaveOrg :exec
INSERT INTO settings_account (tenant_id, business_type, pan, cin, website, updated_at) VALUES ($1, $2, $3, $4, $5, now())
ON CONFLICT (tenant_id) DO UPDATE SET business_type = excluded.business_type, pan = excluded.pan, cin = excluded.cin, website = excluded.website, updated_at = now();

-- name: SaveContact :exec
INSERT INTO settings_account (tenant_id, contact_name, designation, billing_email, mobile, alt_phone, line1, line2, pin, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
ON CONFLICT (tenant_id) DO UPDATE SET contact_name = excluded.contact_name, designation = excluded.designation, billing_email = excluded.billing_email,
    mobile = excluded.mobile, alt_phone = excluded.alt_phone, line1 = excluded.line1, line2 = excluded.line2, pin = excluded.pin, updated_at = now();

-- name: SaveLegal :exec
INSERT INTO settings_profile (tenant_id, legal_name, reg_no, updated_at) VALUES ($1, $2, $3, now())
ON CONFLICT (tenant_id) DO UPDATE SET legal_name = excluded.legal_name, reg_no = excluded.reg_no, updated_at = now();

-- name: Kyc :many
SELECT * FROM settings_kyc WHERE tenant_id = $1 ORDER BY kind;

-- name: KycOf :one
SELECT * FROM settings_kyc WHERE tenant_id = $1 AND kind = $2 FOR UPDATE;

-- name: PutKyc :exec
INSERT INTO settings_kyc (tenant_id, kind, file_key, file_name, mime, size_bytes, uploaded_by, uploaded_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (tenant_id, kind) DO UPDATE SET file_key = excluded.file_key, file_name = excluded.file_name, mime = excluded.mime, size_bytes = excluded.size_bytes,
    status = 'pending', reason = '', uploaded_by = excluded.uploaded_by, uploaded_at = excluded.uploaded_at, reviewed_by = NULL, reviewed_at = NULL;

-- Only the upload the reviewer saw: a newer one waits for its own review.
-- name: ReviewKyc :execrows
UPDATE settings_kyc SET status = $3, reason = $4, reviewed_by = $5, reviewed_at = $6
WHERE tenant_id = $1 AND kind = $2 AND uploaded_at = sqlc.arg(seen)::timestamptz;

-- name: Bank :one
SELECT * FROM settings_bank WHERE tenant_id = $1;

-- name: PutBank :exec
INSERT INTO settings_bank (tenant_id, holder, number_box, number_key, last4, ifsc, account_type, changed_by, changed_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (tenant_id) DO UPDATE SET holder = excluded.holder, number_box = excluded.number_box, number_key = excluded.number_key, last4 = excluded.last4,
    ifsc = excluded.ifsc, account_type = excluded.account_type, status = 'pending', reason = '', changed_by = excluded.changed_by,
    changed_at = excluded.changed_at, reviewed_by = NULL, reviewed_at = NULL;

-- name: ReviewBank :execrows
UPDATE settings_bank SET status = $2, reason = $3, reviewed_by = $4, reviewed_at = $5 WHERE tenant_id = $1 AND changed_at = sqlc.arg(seen)::timestamptz;

-- name: HolidaysBetween :many
SELECT branch_id, day FROM settings_holidays WHERE tenant_id = current_tenant_id() AND day BETWEEN $1 AND $2 ORDER BY day;

-- name: PricesAt :many
SELECT t.id, t.code, t.name, coalesce(p.price_paise, t.price_paise)::bigint AS price_paise, t.active
FROM settings_tariffs t
LEFT JOIN settings_tariff_prices p ON p.tenant_id = t.tenant_id AND p.tariff_id = t.id AND p.branch_id = $1
WHERE t.tenant_id = current_tenant_id() ORDER BY t.code;

-- name: TariffAt :one
SELECT t.id, t.code AS tariff_code, t.name, t.department_id, t.active, coalesce(p.price_paise, t.price_paise)::bigint AS price_paise,
    r.code AS tax_code, r.exempt, r.rate_bp
FROM settings_tariffs t
JOIN settings_tax_rules r ON r.tenant_id = t.tenant_id AND r.id = t.tax_rule_id
LEFT JOIN settings_tariff_prices p ON p.tenant_id = t.tenant_id AND p.tariff_id = t.id AND p.branch_id = sqlc.arg(branch)::uuid
WHERE t.tenant_id = current_tenant_id() AND t.id = sqlc.arg(id)::uuid;
