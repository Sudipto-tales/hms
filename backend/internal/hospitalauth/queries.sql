-- The console also runs some of these with every hospital in sight: each one names its hospital.

-- name: UserByEmail :one
SELECT * FROM users WHERE tenant_id = $1 AND email <> '' AND email = sqlc.arg(email)::text::citext;

-- A username never holds an @, so at most one row matches.
-- name: UserByLogin :one
SELECT * FROM users WHERE tenant_id = $1 AND ((email <> '' AND email = sqlc.arg(login)::text::citext) OR username = sqlc.arg(login)::text::citext);

-- name: Person :one
SELECT sqlc.embed(u),
    EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
        WHERE ur.tenant_id = u.tenant_id AND ur.user_id = u.id AND r.system_key = 'admin')::boolean AS admin,
    EXISTS (SELECT 1 FROM terms_acceptances a
        WHERE a.tenant_id = u.tenant_id AND a.user_id = u.id AND a.version = sqlc.arg(terms)::text)::boolean AS accepted
FROM users u WHERE u.tenant_id = $1 AND u.id = $2;

-- name: LockUser :one
SELECT * FROM users WHERE tenant_id = $1 AND id = $2 FOR UPDATE;

-- name: Admins :many
SELECT u.* FROM users u
WHERE u.tenant_id = $1 AND EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
    WHERE ur.tenant_id = u.tenant_id AND ur.user_id = u.id AND r.system_key = 'admin')
ORDER BY u.created_at, u.id;

-- name: CountUsers :one
SELECT count(*) FROM users WHERE tenant_id = $1 AND status IN ('invited', 'active');

-- name: CreateUser :one
INSERT INTO users (tenant_id, name, email) VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, email) WHERE email <> '' DO NOTHING RETURNING *;

-- name: UpdateInvited :one
UPDATE users SET name = $3, email = $4 WHERE tenant_id = $1 AND id = $2 AND status = 'invited' RETURNING *;

-- name: AddAdminRole :exec
INSERT INTO roles (tenant_id, name, system_key) VALUES ($1, 'Hospital Admin', 'admin')
ON CONFLICT (tenant_id, system_key) DO NOTHING;

-- name: MakeAdmin :execrows
INSERT INTO user_roles (tenant_id, user_id, role_id)
SELECT r.tenant_id, sqlc.arg(user_id)::uuid, r.id FROM roles r WHERE r.tenant_id = $1 AND r.system_key = 'admin';

-- name: Activate :execrows
UPDATE users SET status = 'active', password_hash = $3, question = $4, answer_hash = $5,
    failed_count = 0, lock_count = 0, locked_until = NULL, must_change_password = false,
    password_changed_at = sqlc.arg(at)::timestamptz, updated_at = sqlc.arg(at)::timestamptz
WHERE tenant_id = $1 AND id = $2 AND status = 'invited';

-- name: RecordFailure :one
UPDATE users SET
    failed_count = CASE WHEN failed_count >= 4 THEN 0 ELSE failed_count + 1 END,
    lock_count = CASE WHEN failed_count >= 4 THEN lock_count + 1 ELSE lock_count END,
    locked_until = CASE WHEN failed_count >= 4
        THEN sqlc.arg(at)::timestamptz + interval '15 minutes' * power(2, least(lock_count, 6))
        ELSE NULL END
WHERE tenant_id = $1 AND id = $2 AND (locked_until IS NULL OR locked_until <= sqlc.arg(at)::timestamptz)
RETURNING *;

-- name: SignedIn :execrows
UPDATE users SET failed_count = 0, lock_count = 0, locked_until = NULL, last_login_at = sqlc.arg(at)::timestamptz
WHERE tenant_id = $1 AND id = $2 AND status = 'active' AND (locked_until IS NULL OR locked_until <= sqlc.arg(at)::timestamptz);

-- name: CreateInvite :exec
INSERT INTO user_invites (tenant_id, user_id, token_hash, expires_at) VALUES ($1, $2, $3, $4);

-- name: RevokeInvites :exec
UPDATE user_invites SET revoked_at = sqlc.arg(at)::timestamptz
WHERE tenant_id = $1 AND user_id = $2 AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: OpenInvite :one
SELECT i.id, u.id AS user_id, u.name, u.email FROM user_invites i
JOIN users u ON u.tenant_id = i.tenant_id AND u.id = i.user_id
WHERE i.tenant_id = $1 AND i.token_hash = $2 AND i.accepted_at IS NULL AND i.revoked_at IS NULL
    AND i.expires_at > sqlc.arg(at)::timestamptz AND u.status = 'invited';

-- name: AcceptInvite :execrows
UPDATE user_invites SET accepted_at = sqlc.arg(at)::timestamptz
WHERE tenant_id = $1 AND id = $2 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > sqlc.arg(at)::timestamptz;

-- name: DeviceKnown :one
SELECT EXISTS (SELECT 1 FROM trusted_devices WHERE tenant_id = $1 AND token_hash = $2);

-- name: TrustedUntil :one
SELECT expires_at FROM trusted_devices
WHERE tenant_id = $1 AND user_id = $2 AND token_hash = $3 AND expires_at > sqlc.arg(at)::timestamptz;

-- name: Trust :exec
INSERT INTO trusted_devices (tenant_id, user_id, token_hash, user_agent, ip, expires_at) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, user_id, token_hash) DO UPDATE SET user_agent = excluded.user_agent, ip = excluded.ip, expires_at = excluded.expires_at;

-- name: DropOldDevices :exec
DELETE FROM trusted_devices WHERE tenant_id = $1 AND user_id = $2 AND expires_at <= sqlc.arg(at)::timestamptz;

-- name: ForgetDevice :execrows
DELETE FROM trusted_devices WHERE tenant_id = $1 AND user_id = $2 AND token_hash = $3;

-- name: AcceptTerms :execrows
INSERT INTO terms_acceptances (tenant_id, user_id, version, ip, at) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING;

-- name: SetPhone :exec
UPDATE users SET phone = sqlc.arg(phone)::text WHERE tenant_id = $1 AND id = $2;

-- name: CountByStatus :many
SELECT status, count(*) AS people FROM users WHERE tenant_id = $1 GROUP BY status;

-- name: CountByRole :many
SELECT r.name, r.system_key, count(DISTINCT ur.user_id) AS people FROM roles r
JOIN user_roles ur ON ur.tenant_id = r.tenant_id AND ur.role_id = r.id
JOIN users u ON u.tenant_id = ur.tenant_id AND u.id = ur.user_id AND u.status <> 'disabled'
WHERE r.tenant_id = $1 GROUP BY r.name, r.system_key ORDER BY people DESC, r.name;

-- Password reset requests (step 09).

-- name: StartBackoff :exec
INSERT INTO reset_backoff (tenant_id, email_hash, day_key, attempts, next_allowed_at)
VALUES ($1, $2, '1970-01-01', 0, '1970-01-01') ON CONFLICT DO NOTHING;

-- name: Backoff :one
SELECT * FROM reset_backoff WHERE tenant_id = $1 AND email_hash = $2 FOR UPDATE;

-- name: SetBackoff :exec
UPDATE reset_backoff SET day_key = $3, attempts = $4, next_allowed_at = $5 WHERE tenant_id = $1 AND email_hash = $2;

-- name: ReplaceRequests :many
UPDATE access_requests SET status = 'replaced'
WHERE tenant_id = $1 AND user_id = $2 AND status IN ('pending', 'approved', 'otp_sent', 'otp_ok')
RETURNING id;

-- name: CreateRequest :one
INSERT INTO access_requests (tenant_id, user_id, browser_hash, attempt, ip, user_agent, requested_at, pending_until)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING *;

-- name: RequestByBrowser :one
SELECT * FROM access_requests WHERE tenant_id = $1 AND browser_hash = $2 FOR UPDATE;

-- name: LockRequest :one
SELECT * FROM access_requests WHERE tenant_id = $1 AND id = $2 FOR UPDATE;

-- name: ExpireRequest :exec
UPDATE access_requests SET status = 'expired' WHERE tenant_id = $1 AND id = $2;

-- name: DecideRequest :one
UPDATE access_requests SET status = sqlc.arg(status)::text, decided_by = sqlc.arg(decided_by)::uuid,
    decided_by_name = sqlc.arg(decided_by_name)::text, decided_at = sqlc.arg(at)::timestamptz,
    reason = sqlc.narg(reason)::text, window_expires_at = sqlc.narg(window_expires_at)::timestamptz
WHERE tenant_id = $1 AND id = $2 AND status = 'pending' RETURNING *;

-- name: SetRequestOTP :exec
UPDATE access_requests SET status = 'otp_sent', otp_hash = $3, otp_expires_at = $4, otp_sent_at = $5, otp_tries = 0
WHERE tenant_id = $1 AND id = $2;

-- name: CountOTPTry :one
UPDATE access_requests SET otp_tries = otp_tries + 1 WHERE tenant_id = $1 AND id = $2 RETURNING otp_tries;

-- name: SetRequestStatus :exec
UPDATE access_requests SET status = sqlc.arg(status)::text, sum_answer = sqlc.narg(sum_answer)::integer
WHERE tenant_id = $1 AND id = $2;

-- name: FinishRequest :execrows
UPDATE access_requests SET status = 'done', finished_at = sqlc.arg(at)::timestamptz, sum_answer = NULL
WHERE tenant_id = $1 AND id = $2 AND status = 'otp_ok';

-- name: SetPassword :execrows
UPDATE users SET password_hash = $3, password_changed_at = now(), must_change_password = false, failed_count = 0, lock_count = 0, locked_until = NULL
WHERE tenant_id = $1 AND id = $2 AND status = 'active';

-- name: ForgetAllDevices :exec
DELETE FROM trusted_devices WHERE tenant_id = $1 AND user_id = $2;

-- name: Requests :many
SELECT r.id, r.tenant_id, r.user_id, r.status, r.attempt, r.ip, r.requested_at, r.pending_until, r.decided_by_name,
    r.decided_at, r.reason, r.window_expires_at, r.finished_at, u.name AS user_name, u.email AS user_email, u.phone AS user_phone
FROM access_requests r JOIN users u ON u.tenant_id = r.tenant_id AND u.id = r.user_id
WHERE r.requested_at > sqlc.arg(since)::timestamptz
ORDER BY r.requested_at DESC LIMIT 200;

-- Persona access (step 09).

-- name: Consent :one
SELECT * FROM persona_consents WHERE tenant_id = $1 AND user_id = $2 AND revoked_at IS NULL
    AND (expires_at IS NULL OR expires_at > sqlc.arg(at)::timestamptz);

-- name: RevokeConsent :execrows
UPDATE persona_consents SET revoked_at = sqlc.arg(at)::timestamptz WHERE tenant_id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: GrantConsent :exec
INSERT INTO persona_consents (tenant_id, user_id, granted_by, created_at, expires_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, user_id) WHERE revoked_at IS NULL DO NOTHING;

-- name: Consents :many
SELECT user_id, expires_at FROM persona_consents WHERE tenant_id = $1 AND revoked_at IS NULL
    AND (expires_at IS NULL OR expires_at > sqlc.arg(at)::timestamptz);

-- name: CreatePersona :one
INSERT INTO persona_sessions (tenant_id, user_id, platform_user_id, platform_user_name, reason, can_write, code_hash,
    code_expires_at, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING *;

-- name: RedeemPersona :one
UPDATE persona_sessions SET redeemed_at = sqlc.arg(at)::timestamptz, expires_at = sqlc.arg(expires_at)::timestamptz,
    session_hash = sqlc.arg(session_hash)::bytea
WHERE tenant_id = $1 AND code_hash = $2 AND redeemed_at IS NULL AND ended_at IS NULL AND code_expires_at > sqlc.arg(at)::timestamptz
RETURNING *;

-- name: PersonaBySession :one
SELECT * FROM persona_sessions WHERE tenant_id = $1 AND session_hash = $2 AND ended_at IS NULL
    AND expires_at > sqlc.arg(at)::timestamptz;

-- name: EndPersona :one
UPDATE persona_sessions SET ended_at = sqlc.arg(at)::timestamptz, ended_how = sqlc.arg(how)::text
WHERE tenant_id = $1 AND id = $2 AND ended_at IS NULL RETURNING *;

-- name: EndUserPersonas :many
UPDATE persona_sessions SET ended_at = sqlc.arg(at)::timestamptz, ended_how = sqlc.arg(how)::text
WHERE tenant_id = $1 AND user_id = $2 AND id <> sqlc.arg(keep)::uuid AND ended_at IS NULL
    AND expires_at > sqlc.arg(at)::timestamptz RETURNING *;

-- name: TenantPersonas :many
SELECT * FROM persona_sessions WHERE tenant_id = $1 AND redeemed_at IS NOT NULL ORDER BY created_at DESC LIMIT 20;

-- name: Personas :many
SELECT p.*, u.name AS user_name FROM persona_sessions p
JOIN users u ON u.tenant_id = p.tenant_id AND u.id = p.user_id
WHERE p.created_at > sqlc.arg(since)::timestamptz ORDER BY p.created_at DESC LIMIT 200;

-- name: UsageByRole :many
SELECT r.name, count(DISTINCT u.id) AS people,
    count(DISTINCT u.id) FILTER (WHERE u.last_login_at > sqlc.arg(since)::timestamptz) AS active
FROM roles r
JOIN user_roles ur ON ur.tenant_id = r.tenant_id AND ur.role_id = r.id
JOIN users u ON u.tenant_id = ur.tenant_id AND u.id = ur.user_id AND u.status <> 'disabled'
WHERE r.tenant_id = $1 GROUP BY r.name ORDER BY people DESC, r.name;

-- name: ActiveUsers :one
SELECT count(*) FROM users WHERE tenant_id = $1 AND status = 'active' AND last_login_at > sqlc.arg(since)::timestamptz;

-- name: UserNames :many
SELECT id, name FROM users WHERE tenant_id = current_tenant_id() AND id = ANY(sqlc.arg(ids)::uuid[]);

-- name: AllNames :many
SELECT id, name FROM users WHERE tenant_id = current_tenant_id() ORDER BY name, id;

-- name: AdminSafety :many
SELECT u.tenant_id, count(*) FILTER (WHERE u.status = 'active')::integer AS active,
    count(*) FILTER (WHERE u.status = 'active' AND u.question IS NULL)::integer AS no_question
FROM users u
WHERE EXISTS (SELECT 1 FROM user_roles ur JOIN roles r ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
    WHERE ur.tenant_id = u.tenant_id AND ur.user_id = u.id AND r.system_key = 'admin')
GROUP BY u.tenant_id;

-- name: ActivePeople :many
SELECT id, name FROM users WHERE tenant_id = current_tenant_id() AND status = 'active' ORDER BY name, id;

-- name: Grants :many
SELECT ur.branch_id, r.system_key, rp.perm FROM user_roles ur
JOIN roles r ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
LEFT JOIN role_permissions rp ON rp.tenant_id = r.tenant_id AND rp.role_id = r.id
WHERE ur.tenant_id = $1 AND ur.user_id = $2;

-- name: SeedRole :one
INSERT INTO roles (tenant_id, name, system_key, description) VALUES ($1, $2, $3, $4)
ON CONFLICT DO NOTHING RETURNING id;

-- name: AddRolePerms :exec
INSERT INTO role_permissions (tenant_id, role_id, perm) SELECT $1, $2, unnest(sqlc.arg(perms)::text[]) ON CONFLICT DO NOTHING;

-- name: DropRolePerms :exec
DELETE FROM role_permissions WHERE tenant_id = $1 AND role_id = $2 AND perm = ANY(sqlc.arg(perms)::text[]);

-- name: Roles :many
SELECT r.id, r.name, r.system_key, r.description,
    coalesce((SELECT array_agg(rp.perm ORDER BY rp.perm) FROM role_permissions rp WHERE rp.tenant_id = r.tenant_id AND rp.role_id = r.id), '{}')::text[] AS perms,
    (SELECT count(DISTINCT ur.user_id) FROM user_roles ur JOIN users u ON u.tenant_id = ur.tenant_id AND u.id = ur.user_id AND u.employed
        WHERE ur.tenant_id = r.tenant_id AND ur.role_id = r.id)::integer AS people
FROM roles r WHERE r.tenant_id = $1
ORDER BY r.system_key = 'admin' DESC, r.system_key IS NULL, r.created_at, r.name;

-- name: LockRole :one
SELECT * FROM roles WHERE tenant_id = $1 AND id = $2 FOR UPDATE;

-- name: RolePerms :many
SELECT perm FROM role_permissions WHERE tenant_id = $1 AND role_id = $2 ORDER BY perm;

-- name: NewRole :one
INSERT INTO roles (tenant_id, name, description) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING RETURNING id;

-- name: RoleNameTaken :one
SELECT EXISTS (SELECT 1 FROM roles WHERE tenant_id = $1 AND lower(name) = lower(sqlc.arg(name)) AND id <> $2);

-- name: EditRole :exec
UPDATE roles SET name = $3, description = $4, updated_at = sqlc.arg(at)::timestamptz WHERE tenant_id = $1 AND id = $2;

-- name: RoleHolders :one
SELECT count(*) FROM user_roles WHERE tenant_id = $1 AND role_id = $2;

-- name: DropRole :execrows
DELETE FROM roles r WHERE r.tenant_id = $1 AND r.id = $2 AND r.system_key IS NULL
    AND NOT EXISTS (SELECT 1 FROM user_roles ur WHERE ur.tenant_id = r.tenant_id AND ur.role_id = r.id);

-- name: StaffList :many
SELECT u.id, u.code, u.name, u.email, u.phone, u.username, u.job_type, u.department_id, u.branch_id, u.status,
    u.employed, u.last_login_at, u.must_change_password, u.login_requested_at, u.role_pending, u.owner,
    EXISTS (SELECT 1 FROM user_invites i WHERE i.tenant_id = u.tenant_id AND i.user_id = u.id AND i.accepted_at IS NULL
        AND i.revoked_at IS NULL AND i.expires_at > sqlc.arg(at)::timestamptz)::boolean AS link_open
FROM users u
WHERE u.tenant_id = $1 AND (sqlc.narg(branch)::uuid IS NULL OR u.branch_id = sqlc.narg(branch))
ORDER BY u.employed DESC, u.seq;

-- name: StaffRoles :many
SELECT ur.user_id, ur.role_id, ur.branch_id, r.name, r.system_key FROM user_roles ur
JOIN roles r ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
JOIN users u ON u.tenant_id = ur.tenant_id AND u.id = ur.user_id
WHERE ur.tenant_id = $1 AND (sqlc.narg(user_id)::uuid IS NULL OR ur.user_id = sqlc.narg(user_id))
    AND (sqlc.narg(branch)::uuid IS NULL OR u.branch_id = sqlc.narg(branch))
ORDER BY r.name, ur.branch_id NULLS FIRST;

-- name: AddStaff :one
INSERT INTO users (tenant_id, name, email, phone, job_type, department_id, branch_id, gender, joined_on, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'none') RETURNING *;

-- name: EditStaff :one
UPDATE users SET name = $3, email = $4, phone = $5, job_type = $6, department_id = $7, branch_id = $8,
    gender = $9, joined_on = $10, updated_at = sqlc.arg(at)::timestamptz
WHERE tenant_id = $1 AND id = $2 RETURNING *;

-- name: EmailTaken :one
SELECT EXISTS (SELECT 1 FROM users WHERE tenant_id = $1 AND email <> '' AND email = sqlc.arg(email)::text::citext AND id <> $2);

-- name: UsernameTaken :one
SELECT EXISTS (SELECT 1 FROM users WHERE tenant_id = $1 AND username = sqlc.arg(username)::text::citext AND id <> $2);

-- name: Usernames :many
SELECT username::text FROM users WHERE tenant_id = $1 AND username LIKE sqlc.arg(prefix)::text || '%';

-- name: SetEmployed :exec
UPDATE users SET employed = $3, updated_at = sqlc.arg(at)::timestamptz WHERE tenant_id = $1 AND id = $2;

-- name: SetLoginStatus :exec
UPDATE users SET status = $3, updated_at = sqlc.arg(at)::timestamptz WHERE tenant_id = $1 AND id = $2;

-- A new link: the old password stops working until the person sets one.
-- name: LoginByLink :exec
UPDATE users SET status = 'invited', username = sqlc.narg(username), password_hash = NULL, question = NULL, answer_hash = NULL,
    must_change_password = false, failed_count = 0, lock_count = 0, locked_until = NULL, updated_at = sqlc.arg(at)::timestamptz
WHERE tenant_id = $1 AND id = $2;

-- name: LoginBySlip :exec
UPDATE users SET status = 'active', username = $3, password_hash = $4, question = NULL, answer_hash = NULL,
    must_change_password = true, failed_count = 0, lock_count = 0, locked_until = NULL, updated_at = sqlc.arg(at)::timestamptz
WHERE tenant_id = $1 AND id = $2;

-- name: SetOwnPassword :execrows
UPDATE users SET password_hash = $3, question = coalesce(sqlc.narg(question), question), answer_hash = coalesce(sqlc.narg(answer_hash), answer_hash),
    must_change_password = false, password_changed_at = sqlc.arg(at)::timestamptz, updated_at = sqlc.arg(at)::timestamptz
WHERE tenant_id = $1 AND id = $2 AND status = 'active' AND must_change_password;

-- name: AddUserRole :exec
INSERT INTO user_roles (tenant_id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING;

-- name: DropUserRole :exec
DELETE FROM user_roles WHERE tenant_id = $1 AND user_id = $2 AND role_id = $3 AND branch_id IS NOT DISTINCT FROM sqlc.narg(branch_id)::uuid;

-- name: ActiveAdmins :one
SELECT count(DISTINCT u.id) FROM users u
JOIN user_roles ur ON ur.tenant_id = u.tenant_id AND ur.user_id = u.id
JOIN roles r ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id AND r.system_key = 'admin'
WHERE u.tenant_id = $1 AND u.status = 'active' AND u.employed AND u.id <> sqlc.arg(other_than)::uuid;

-- name: LockAdmins :exec
SELECT pg_advisory_xact_lock(hashtext('admins:' || sqlc.arg(tenant_id)::uuid::text));

-- name: UserByID :one
SELECT * FROM users WHERE tenant_id = $1 AND id = $2;

-- The same lock the numbering trigger takes: two adds at once see each other.
-- name: LockStaff :exec
SELECT pg_advisory_xact_lock(hashtext('users_seq:' || sqlc.arg(tenant_id)::uuid::text));

-- name: StaffTwin :one
SELECT EXISTS (SELECT 1 FROM users WHERE tenant_id = $1 AND lower(name) = lower(sqlc.arg(name)) AND phone = sqlc.arg(phone) AND employed);

-- A staff member's own reset: no one has to approve it, so its window opens at once.
-- name: CreateSelfRequest :one
INSERT INTO access_requests (tenant_id, user_id, browser_hash, attempt, ip, user_agent, requested_at, pending_until, status,
    decided_at, decided_by_name, window_expires_at)
VALUES ($1, $2, $3, $4, $5, $6, sqlc.arg(at)::timestamptz, sqlc.arg(at)::timestamptz, 'approved', sqlc.arg(at)::timestamptz, 'self (OTP)', sqlc.arg(window_until)::timestamptz)
RETURNING *;

-- name: ExpirePassword :exec
UPDATE users SET must_change_password = true WHERE tenant_id = $1 AND id = $2 AND status = 'active';

-- name: RequestLogin :execrows
UPDATE users SET login_requested_at = sqlc.arg(at)::timestamptz, login_requested_by = sqlc.arg(by)::uuid
WHERE tenant_id = $1 AND id = $2 AND status = 'none' AND employed AND login_requested_at IS NULL;

-- name: ClearLoginRequest :exec
UPDATE users SET login_requested_at = NULL, login_requested_by = NULL WHERE tenant_id = $1 AND id = $2;

-- name: SetRolePending :exec
UPDATE users SET role_pending = $3 WHERE tenant_id = $1 AND id = $2;

-- name: OwnIfNone :exec
UPDATE users u SET owner = true WHERE u.tenant_id = $1 AND u.id = $2 AND NOT EXISTS (SELECT 1 FROM users o WHERE o.tenant_id = u.tenant_id AND o.owner);

-- name: Owner :one
SELECT * FROM users WHERE tenant_id = $1 AND owner;

-- name: DropOwner :exec
UPDATE users SET owner = false WHERE tenant_id = $1 AND id = $2 AND owner;

-- name: MakeOwner :execrows
UPDATE users SET owner = true WHERE tenant_id = $1 AND id = $2 AND status = 'active' AND employed;

-- name: LockOwner :exec
SELECT pg_advisory_xact_lock(hashtext('owner:' || sqlc.arg(tenant_id)::uuid::text));

-- name: DoctorPeople :many
SELECT id, code, name, branch_id, department_id, status FROM users
WHERE tenant_id = current_tenant_id() AND job_type = 'doctor' AND employed ORDER BY name, id;

-- name: DoctorPerson :one
SELECT id, code, name, branch_id, department_id, status FROM users
WHERE tenant_id = current_tenant_id() AND id = $1 AND job_type = 'doctor' AND employed;

-- name: NamesOf :many
SELECT id, name FROM users WHERE tenant_id = current_tenant_id() AND id = ANY(@ids::uuid[]);

-- name: UserContact :one
SELECT name, email, phone FROM users WHERE tenant_id = current_tenant_id() AND id = $1;

-- name: EmployeeList :many
SELECT id, code, name, job_type, branch_id, department_id, joined_on, employed, email, phone FROM users WHERE tenant_id = current_tenant_id() ORDER BY name, id;

-- name: Holders :many
-- Active people whose role allows perm at a branch. full: the role holds everything (admin).
SELECT DISTINCT u.id, (r.system_key IS NOT DISTINCT FROM 'admin')::boolean AS full_access
FROM users u
JOIN user_roles ur ON ur.tenant_id = u.tenant_id AND ur.user_id = u.id
JOIN roles r ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
WHERE u.tenant_id = current_tenant_id() AND u.status = 'active' AND (ur.branch_id IS NULL OR ur.branch_id = sqlc.arg(branch)::uuid)
  AND (r.system_key = 'admin' OR EXISTS (SELECT 1 FROM role_permissions p WHERE p.tenant_id = r.tenant_id AND p.role_id = r.id AND p.perm = sqlc.arg(perm)));
