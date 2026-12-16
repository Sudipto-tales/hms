-- name: HoldPay :exec
SELECT pg_advisory_xact_lock(hashtext('payroll:' || current_tenant_id()::text));

-- name: Settings :one
SELECT * FROM statutory_settings WHERE tenant_id = current_tenant_id();

-- name: SaveSettings :exec
INSERT INTO statutory_settings (tenant_id, rates, reviewed_by, reviewed_on, updated_by, updated_at) VALUES (current_tenant_id(), $1, $2, $3, $4, $5)
ON CONFLICT (tenant_id) DO UPDATE SET rates = excluded.rates, reviewed_by = excluded.reviewed_by, reviewed_on = excluded.reviewed_on,
    updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: SalariesAt :many
-- Each person's salary in a month: the latest that had started.
SELECT DISTINCT ON (user_id) * FROM salary_structures WHERE tenant_id = current_tenant_id() AND from_month <= @month ORDER BY user_id, from_month DESC;

-- name: SalaryHistory :many
SELECT * FROM salary_structures WHERE tenant_id = current_tenant_id() AND user_id = $1 ORDER BY from_month DESC;

-- name: SaveSalary :exec
INSERT INTO salary_structures (tenant_id, user_id, from_month, basic, hra, special, pf, esi, updated_by, updated_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (tenant_id, user_id, from_month) DO UPDATE SET basic = excluded.basic, hra = excluded.hra, special = excluded.special,
    pf = excluded.pf, esi = excluded.esi, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: Profiles :many
SELECT * FROM pay_profiles WHERE tenant_id = current_tenant_id();

-- name: Profile :one
SELECT * FROM pay_profiles WHERE tenant_id = current_tenant_id() AND user_id = $1;

-- name: SaveProfile :exec
INSERT INTO pay_profiles (tenant_id, user_id, pan, uan, esi_no, bank_name, ifsc, account, account_key, last4, last_day, opening_fy, opening_gross, opening_tds, updated_by, updated_at)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (tenant_id, user_id) DO UPDATE SET pan = excluded.pan, uan = excluded.uan, esi_no = excluded.esi_no, bank_name = excluded.bank_name, ifsc = excluded.ifsc,
    account = excluded.account, account_key = excluded.account_key, last4 = excluded.last4, last_day = excluded.last_day, opening_fy = excluded.opening_fy,
    opening_gross = excluded.opening_gross, opening_tds = excluded.opening_tds, updated_by = excluded.updated_by, updated_at = excluded.updated_at;

-- name: Overrides :many
SELECT * FROM pay_overrides WHERE tenant_id = current_tenant_id() AND month = $1;

-- name: SetOverride :exec
INSERT INTO pay_overrides (tenant_id, month, user_id, halves, reason, set_by, set_at) VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, month, user_id) DO UPDATE SET halves = excluded.halves, reason = excluded.reason, set_by = excluded.set_by, set_at = excluded.set_at;

-- name: DropOverride :execrows
DELETE FROM pay_overrides WHERE tenant_id = current_tenant_id() AND month = $1 AND user_id = $2;

-- name: Runs :many
SELECT * FROM payroll_runs WHERE tenant_id = current_tenant_id() ORDER BY month DESC;

-- name: AddRun :exec
INSERT INTO payroll_runs (tenant_id, month, status, processed_by, processed_at) VALUES (current_tenant_id(), $1, 'processed', $2, $3);

-- name: ApproveRun :execrows
UPDATE payroll_runs SET status = 'approved', approved_by = @who::uuid, approved_at = @at::timestamptz WHERE tenant_id = current_tenant_id() AND month = @month AND status = 'processed';

-- name: PublishRun :execrows
UPDATE payroll_runs SET status = 'published', published_by = @who::uuid, published_at = @at::timestamptz WHERE tenant_id = current_tenant_id() AND month = @month AND status = 'approved';

-- name: DropSlips :exec
DELETE FROM payslips WHERE tenant_id = current_tenant_id() AND month = $1;

-- name: DropRun :exec
DELETE FROM payroll_runs WHERE tenant_id = current_tenant_id() AND month = $1;

-- name: AddSlip :exec
INSERT INTO payslips (tenant_id, month, user_id, code, name, job_type, branch_id, days, lop_halves, basic, hra, special, gross, lop, earned, pf, esi, pt, tds, net,
    employer_pf, employer_esi, pan, uan, esi_no, bank_name, ifsc, account, account_key, last4)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29);

-- name: Slips :many
SELECT * FROM payslips WHERE tenant_id = current_tenant_id() AND month = $1 ORDER BY name, user_id;

-- name: PaidSince :many
-- Earlier months are always published: a month can't be run before the one before it is.
SELECT user_id, sum(earned)::bigint AS earned, sum(tds)::bigint AS tds FROM payslips
WHERE tenant_id = current_tenant_id() AND month >= @since AND month < @before GROUP BY user_id;

-- name: MySlips :many
SELECT sqlc.embed(p) FROM payslips p JOIN payroll_runs r ON r.tenant_id = p.tenant_id AND r.month = p.month AND r.status = 'published'
WHERE p.tenant_id = current_tenant_id() AND p.user_id = $1 ORDER BY p.month DESC LIMIT 60;
