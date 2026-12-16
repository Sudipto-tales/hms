-- name: Rules :one
SELECT * FROM attendance_rules WHERE tenant_id = current_tenant_id();

-- name: AddRules :execrows
INSERT INTO attendance_rules (tenant_id, starts_on) VALUES (current_tenant_id(), $1) ON CONFLICT DO NOTHING;

-- name: SetRules :exec
UPDATE attendance_rules SET grace_minutes = $1, half_day_minutes = $2, day_starts = $3, day_ends = $4, week_off = $5, exempt_jobs = $6, starts_on = $7, updated_at = now()
WHERE tenant_id = current_tenant_id();

-- name: ShareHR :exec
-- Writers share it; locking a month's pay takes it alone.
SELECT pg_advisory_xact_lock_shared(hashtext('hr:' || current_tenant_id()::text));

-- name: HoldHR :exec
SELECT pg_advisory_xact_lock(hashtext('hr:' || current_tenant_id()::text));

-- name: LockedMonths :many
SELECT month FROM attendance_locks WHERE tenant_id = current_tenant_id() AND month BETWEEN @from_month AND @to_month;

-- name: AddLock :exec
INSERT INTO attendance_locks (tenant_id, month) VALUES (current_tenant_id(), $1) ON CONFLICT DO NOTHING;

-- name: DropLock :exec
DELETE FROM attendance_locks WHERE tenant_id = current_tenant_id() AND month = $1;

-- name: Records :many
SELECT * FROM attendance_records WHERE tenant_id = current_tenant_id() AND user_id = ANY(@people::uuid[]) AND day BETWEEN @from_day AND @to_day;

-- name: Record :one
SELECT * FROM attendance_records WHERE tenant_id = current_tenant_id() AND user_id = $1 AND day = $2 FOR UPDATE;

-- name: OpenRecord :one
-- The latest check-in of the last 20 hours, whether or not it is closed.
SELECT * FROM attendance_records WHERE tenant_id = current_tenant_id() AND user_id = $1 AND check_in > @since ORDER BY day DESC LIMIT 1 FOR UPDATE;

-- name: CheckIn :execrows
INSERT INTO attendance_records (tenant_id, user_id, day, branch_id, check_in, source) VALUES (current_tenant_id(), $1, $2, $3, $4, $5)
ON CONFLICT DO NOTHING;

-- name: CheckOut :exec
UPDATE attendance_records SET check_out = $3 WHERE tenant_id = current_tenant_id() AND user_id = $1 AND day = $2;

-- name: PutRecord :exec
INSERT INTO attendance_records (tenant_id, user_id, day, branch_id, check_in, check_out, mark, source, corrected)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, 'manual', true)
ON CONFLICT (tenant_id, user_id, day) DO UPDATE SET check_in = EXCLUDED.check_in, check_out = EXCLUDED.check_out, mark = EXCLUDED.mark, corrected = true;

-- name: AddCorrection :one
INSERT INTO attendance_corrections (tenant_id, user_id, day, check_in, check_out, mark, reason, status, asked_by, asked_at, decided_by, decided_at, was_in, was_out, was_mark)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id;

-- name: Correction :one
SELECT * FROM attendance_corrections WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: Corrections :many
SELECT * FROM attendance_corrections WHERE tenant_id = current_tenant_id() AND (sqlc.narg(person)::uuid IS NULL OR user_id = sqlc.narg(person))
  AND (status = 'pending' OR asked_at > @since) ORDER BY (status = 'pending') DESC, asked_at DESC LIMIT 200;

-- name: DecideCorrection :exec
UPDATE attendance_corrections SET status = $2, decided_by = $3, decided_at = $4, note = $5, was_in = $6, was_out = $7, was_mark = $8
WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: AddType :one
INSERT INTO leave_types (tenant_id, name, paid, yearly_halves, carry_halves, max_days, notice_days, every_day, note, active, position)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, (SELECT coalesce(max(x.position), 0) + 1 FROM leave_types x WHERE x.tenant_id = current_tenant_id()))
RETURNING id;

-- name: EditType :execrows
UPDATE leave_types SET name = $2, paid = $3, yearly_halves = $4, carry_halves = $5, max_days = $6, notice_days = $7, every_day = $8, note = $9, active = $10
WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Types :many
SELECT * FROM leave_types WHERE tenant_id = current_tenant_id() ORDER BY position, name;

-- name: TypeUsed :one
SELECT EXISTS (SELECT 1 FROM leave_requests WHERE tenant_id = current_tenant_id() AND type_id = $1);

-- name: HoldPerson :exec
-- One change at a time to a person's leave.
SELECT pg_advisory_xact_lock(hashtext('leave:' || sqlc.arg(person)::uuid::text));

-- name: Balances :many
SELECT * FROM leave_balances WHERE tenant_id = current_tenant_id() AND user_id = $1 AND year = $2;

-- name: AddBalance :exec
INSERT INTO leave_balances (tenant_id, user_id, type_id, year, carried_halves) VALUES (current_tenant_id(), $1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- name: Adjust :exec
UPDATE leave_balances SET adjusted_halves = $4 WHERE tenant_id = current_tenant_id() AND user_id = $1 AND type_id = $2 AND year = $3;

-- name: Taken :many
-- Halves a person has taken or asked for in a year, by type.
SELECT r.type_id, r.status, sum(d.halves)::int AS halves FROM leave_days d JOIN leave_requests r ON r.tenant_id = d.tenant_id AND r.id = d.request_id
WHERE d.tenant_id = current_tenant_id() AND d.user_id = $1 AND d.day BETWEEN @from_day AND @to_day GROUP BY 1, 2;

-- name: LeaveByKey :one
SELECT * FROM leave_requests WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddLeave :one
INSERT INTO leave_requests (tenant_id, user_id, type_id, from_day, to_day, half, halves, reason, asked_by, asked_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING *;

-- name: AddLeaveDay :exec
INSERT INTO leave_days (tenant_id, user_id, day, request_id, halves) VALUES (current_tenant_id(), $1, $2, $3, $4);

-- name: DropLeaveDays :exec
DELETE FROM leave_days WHERE tenant_id = current_tenant_id() AND request_id = $1;

-- name: Leave :one
SELECT * FROM leave_requests WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: DecideLeave :exec
UPDATE leave_requests SET status = $2, decided_by = $3, decided_at = $4, note = $5, doctor_leave_id = $6 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Leaves :many
SELECT * FROM leave_requests WHERE tenant_id = current_tenant_id() AND (sqlc.narg(person)::uuid IS NULL OR user_id = sqlc.narg(person))
  AND (status = 'pending' OR to_day >= @since) ORDER BY (status = 'pending') DESC, asked_at DESC LIMIT 500;

-- name: LeaveDays :many
SELECT d.user_id, d.day, d.halves, d.request_id, r.status, t.name, t.paid FROM leave_days d
JOIN leave_requests r ON r.tenant_id = d.tenant_id AND r.id = d.request_id JOIN leave_types t ON t.tenant_id = r.tenant_id AND t.id = r.type_id
WHERE d.tenant_id = current_tenant_id() AND d.user_id = ANY(@people::uuid[]) AND d.day BETWEEN @from_day AND @to_day;

-- name: Shifts :many
SELECT * FROM shift_templates WHERE tenant_id = current_tenant_id() ORDER BY position, code;

-- name: AddShift :one
INSERT INTO shift_templates (tenant_id, code, name, starts, ends, tone, active, position)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, (SELECT coalesce(max(x.position), 0) + 1 FROM shift_templates x WHERE x.tenant_id = current_tenant_id())) RETURNING id;

-- name: EditShift :execrows
UPDATE shift_templates SET code = $2, name = $3, starts = $4, ends = $5, tone = $6, active = $7 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: ShiftPlanned :one
SELECT EXISTS (SELECT 1 FROM rosters WHERE tenant_id = current_tenant_id() AND pub_shift_id = @shift::uuid);

-- name: Roster :many
SELECT * FROM rosters WHERE tenant_id = current_tenant_id() AND user_id = ANY(@people::uuid[]) AND day BETWEEN @from_day AND @to_day;

-- name: LockRoster :many
SELECT * FROM rosters WHERE tenant_id = current_tenant_id() AND user_id = ANY(@people::uuid[]) AND day = @day ORDER BY user_id FOR UPDATE;

-- name: Plan :exec
INSERT INTO rosters (tenant_id, user_id, day, shift_id, off) VALUES (current_tenant_id(), $1, $2, $3, $4)
ON CONFLICT (tenant_id, user_id, day) DO UPDATE SET shift_id = EXCLUDED.shift_id, off = EXCLUDED.off;

-- name: CopyWeek :execrows
-- Fills the empty days of a week from the week before.
INSERT INTO rosters AS r (tenant_id, user_id, day, shift_id, off)
SELECT o.tenant_id, o.user_id, o.day + 7, o.shift_id, o.off FROM rosters o LEFT JOIN shift_templates s ON s.tenant_id = o.tenant_id AND s.id = o.shift_id
WHERE o.tenant_id = current_tenant_id() AND o.user_id = ANY(@people::uuid[]) AND o.day BETWEEN sqlc.arg(from_day)::date AND sqlc.arg(to_day)::date
  AND (o.off OR s.active)
ON CONFLICT (tenant_id, user_id, day) DO UPDATE SET shift_id = EXCLUDED.shift_id, off = EXCLUDED.off WHERE r.shift_id IS NULL AND NOT r.off;

-- name: Publish :many
UPDATE rosters SET pub_shift_id = shift_id, pub_off = off
WHERE tenant_id = current_tenant_id() AND user_id = ANY(@people::uuid[]) AND day BETWEEN @from_day AND @to_day
  AND (pub_shift_id IS DISTINCT FROM shift_id OR pub_off <> off) RETURNING user_id;

-- name: SetBoth :exec
UPDATE rosters SET shift_id = $3, off = $4, pub_shift_id = $3, pub_off = $4 WHERE tenant_id = current_tenant_id() AND user_id = $1 AND day = $2;

-- name: SwapByKey :one
SELECT * FROM shift_swaps WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: AddSwap :one
INSERT INTO shift_swaps (tenant_id, day, from_user, to_user, from_shift, to_shift, reason, asked_at, client_key)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8) RETURNING id;

-- name: Swap :one
SELECT * FROM shift_swaps WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: Swaps :many
SELECT * FROM shift_swaps WHERE tenant_id = current_tenant_id() AND day >= @since AND (from_user = ANY(@people::uuid[]) OR to_user = ANY(@people::uuid[]))
ORDER BY day, asked_at LIMIT 300;

-- name: SetSwap :exec
UPDATE shift_swaps SET status = $2, decided_by = $3, decided_at = $4 WHERE tenant_id = current_tenant_id() AND id = $1;
