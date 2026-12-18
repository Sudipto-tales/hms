-- name: ByClientKey :one
SELECT * FROM appointments WHERE tenant_id = current_tenant_id() AND client_key = $1;

-- name: Book :one
INSERT INTO appointments (tenant_id, branch_id, patient_id, doctor_id, starts_at, ends_at, day, visit, channel, notes, remind, reminded, client_key, created_by)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING *;

-- name: BookOnline :one
INSERT INTO appointments (tenant_id, branch_id, patient_id, doctor_id, starts_at, ends_at, day, visit, channel, notes, remind, reminded, client_key, portal_account)
VALUES (current_tenant_id(), $1, $2, $3, $4, $5, $6, 'opd', 'online', $7, true, $8, $9, $10) RETURNING *;

-- name: Upcoming :many
SELECT * FROM appointments WHERE tenant_id = current_tenant_id() AND patient_id = $1 AND status = 'booked' AND starts_at > @now::timestamptz;

-- name: Appointment :one
SELECT * FROM appointments WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: LockAppointment :one
SELECT * FROM appointments WHERE tenant_id = current_tenant_id() AND id = $1 FOR UPDATE;

-- name: Taken :many
SELECT starts_at FROM appointments
WHERE tenant_id = current_tenant_id() AND doctor_id = $1 AND status <> 'cancelled' AND starts_at >= @since::timestamptz AND starts_at < @upto::timestamptz;

-- name: Between :many
SELECT * FROM appointments
WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND starts_at >= @since::timestamptz AND starts_at < @upto::timestamptz
ORDER BY starts_at, doctor_id;

-- name: OfDay :many
SELECT * FROM appointments WHERE tenant_id = current_tenant_id() AND branch_id = $1 AND day = $2 ORDER BY starts_at, doctor_id;

-- name: OfPatient :many
SELECT * FROM appointments WHERE tenant_id = current_tenant_id() AND patient_id = $1 ORDER BY starts_at DESC LIMIT 100;

-- name: SetStatus :exec
UPDATE appointments SET status = $2, token = $3, cancel_reason = $4, updated_at = now() WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Move :exec
UPDATE appointments SET starts_at = $2, ends_at = $3, day = $4, reminded = $5, branch_id = $6, updated_at = now() WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: Due :many
SELECT id FROM appointments
WHERE tenant_id = current_tenant_id() AND status = 'booked' AND remind AND reminded < 2 AND starts_at > @now::timestamptz AND starts_at <= @upto::timestamptz
  AND (reminded = 0 OR starts_at <= @soon::timestamptz)
ORDER BY starts_at LIMIT 500;

-- name: SetReminded :exec
UPDATE appointments SET reminded = $2 WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: MissedBefore :many
UPDATE appointments SET status = 'no_show', updated_at = now()
WHERE tenant_id = current_tenant_id() AND status = 'booked' AND day < $1 RETURNING id, starts_at;

-- name: NextToken :one
SELECT (coalesce(max(token), 0) + 1)::int FROM appointments WHERE tenant_id = current_tenant_id() AND doctor_id = $1 AND day = $2;

-- name: LockDoctorDay :exec
SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0));

-- name: NextWaiting :one
SELECT * FROM appointments WHERE tenant_id = current_tenant_id() AND doctor_id = $1 AND day = $2 AND branch_id = $3 AND status = 'checked_in'
ORDER BY token LIMIT 1 FOR UPDATE;

-- name: WithDoctor :many
SELECT * FROM appointments WHERE tenant_id = current_tenant_id() AND doctor_id = $1 AND day = $2 AND status = 'with_doctor' FOR UPDATE;

-- name: AddEvent :exec
INSERT INTO appointment_events (tenant_id, appointment_id, status, starts_at, reason, by_user) VALUES (current_tenant_id(), $1, $2, $3, $4, $5);

-- name: AddOnlineEvent :exec
INSERT INTO appointment_events (tenant_id, appointment_id, status, starts_at, reason, by_portal) VALUES (current_tenant_id(), $1, $2, $3, $4, true);

-- name: Events :many
SELECT * FROM appointment_events WHERE tenant_id = current_tenant_id() AND appointment_id = $1 ORDER BY id;

-- name: MoveAppointments :execrows
UPDATE appointments SET patient_id = @into_id WHERE tenant_id = current_tenant_id() AND patient_id = @from_id;

-- name: Facts :many
-- Patients who came, and those each doctor has seen, per branch and day.
SELECT branch_id, day, (CASE WHEN GROUPING(doctor_id) = 1 THEN 'visits' ELSE 'doctor_seen' END)::text AS kind, coalesce(doctor_id::text, '')::text AS key,
       (CASE WHEN GROUPING(doctor_id) = 1 THEN count(*) ELSE count(*) FILTER (WHERE status = 'completed') END)::bigint AS count
FROM appointments
WHERE tenant_id = current_tenant_id() AND status IN ('checked_in', 'with_doctor', 'completed')
  AND (sqlc.narg(branch)::uuid IS NULL OR branch_id = sqlc.narg(branch)) AND day >= sqlc.arg(from_day)::date AND day <= sqlc.arg(to_day)::date
GROUP BY GROUPING SETS ((branch_id, day), (branch_id, day, doctor_id));
