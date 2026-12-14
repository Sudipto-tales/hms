-- name: Profiles :many
SELECT * FROM doctor_profiles WHERE tenant_id = current_tenant_id();

-- name: Profile :one
SELECT * FROM doctor_profiles WHERE tenant_id = current_tenant_id() AND user_id = $1;

-- name: LockProfile :one
SELECT * FROM doctor_profiles WHERE tenant_id = current_tenant_id() AND user_id = $1 FOR UPDATE;

-- name: RegTaken :one
SELECT EXISTS (SELECT 1 FROM doctor_profiles WHERE tenant_id = current_tenant_id() AND reg_no = $1 AND user_id <> $2);

-- name: SaveProfile :one
INSERT INTO doctor_profiles (tenant_id, user_id, specialty, reg_no, council, qualification, fee_paise, followup_paise, followup_days, room)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (tenant_id, user_id) DO UPDATE SET specialty = EXCLUDED.specialty, reg_no = EXCLUDED.reg_no, council = EXCLUDED.council,
    qualification = EXCLUDED.qualification, fee_paise = EXCLUDED.fee_paise, followup_paise = EXCLUDED.followup_paise,
    followup_days = EXCLUDED.followup_days, room = EXCLUDED.room, updated_at = now()
RETURNING (xmax = 0) AS created;

-- name: AllSessions :many
SELECT * FROM doctor_schedules WHERE tenant_id = current_tenant_id() ORDER BY weekday, starts;

-- name: SessionsOf :many
SELECT * FROM doctor_schedules WHERE tenant_id = current_tenant_id() AND user_id = $1 ORDER BY weekday, starts;

-- name: DropSessions :exec
DELETE FROM doctor_schedules WHERE tenant_id = current_tenant_id() AND user_id = $1 AND branch_id = $2;

-- name: AddSession :exec
INSERT INTO doctor_schedules (tenant_id, user_id, branch_id, weekday, starts, ends, slot_minutes, max_patients)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7);

-- name: LeavesFrom :many
SELECT * FROM doctor_leaves WHERE tenant_id = current_tenant_id() AND user_id = $1 AND to_day >= @since::date ORDER BY from_day;

-- name: LeavesOn :many
SELECT user_id, from_day, to_day FROM doctor_leaves WHERE tenant_id = current_tenant_id() AND from_day <= @day::date AND to_day >= @day::date;

-- name: LeaveClash :one
SELECT EXISTS (SELECT 1 FROM doctor_leaves WHERE tenant_id = current_tenant_id() AND user_id = $1
    AND from_day <= @to_day::date AND to_day >= @from_day::date);

-- name: AddLeave :one
INSERT INTO doctor_leaves (tenant_id, user_id, from_day, to_day, reason, created_by)
VALUES (current_tenant_id(), $1, @from_day::date, @to_day::date, $2, $3) RETURNING id;

-- name: LeaveByID :one
SELECT * FROM doctor_leaves WHERE tenant_id = current_tenant_id() AND user_id = $1 AND id = $2;

-- name: DropLeave :exec
DELETE FROM doctor_leaves WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: ExceptionsFrom :many
SELECT * FROM schedule_exceptions WHERE tenant_id = current_tenant_id() AND user_id = $1 AND day >= @since::date ORDER BY day, branch_id;

-- name: ExceptionsOn :many
SELECT * FROM schedule_exceptions WHERE tenant_id = current_tenant_id() AND day = @day::date;

-- name: ExceptionsOfOn :many
SELECT * FROM schedule_exceptions WHERE tenant_id = current_tenant_id() AND user_id = $1 AND day = @day::date;

-- name: AddException :one
INSERT INTO schedule_exceptions (tenant_id, user_id, branch_id, day, kind, starts, ends, slot_minutes, max_patients, note)
VALUES (current_tenant_id(), $1, $2, @day::date, $3, $4, $5, $6, $7, $8)
ON CONFLICT (tenant_id, user_id, branch_id, day) DO NOTHING RETURNING id;

-- name: ExceptionByID :one
SELECT * FROM schedule_exceptions WHERE tenant_id = current_tenant_id() AND user_id = $1 AND id = $2;

-- name: DropException :exec
DELETE FROM schedule_exceptions WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: ScheduledDoctors :one
SELECT count(DISTINCT user_id) FROM doctor_schedules WHERE tenant_id = current_tenant_id();
