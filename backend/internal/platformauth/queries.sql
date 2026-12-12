-- name: UserByEmail :one
SELECT * FROM platform_users WHERE email = sqlc.arg(email)::text::citext;

-- name: User :one
SELECT * FROM platform_users WHERE id = $1;

-- name: LockUser :one
SELECT * FROM platform_users WHERE id = $1 FOR UPDATE;

-- name: Users :many
SELECT * FROM platform_users ORDER BY name, id;

-- name: ActiveOwners :many
SELECT * FROM platform_users WHERE role = 'owner' AND status = 'active';

-- name: CreateUser :one
INSERT INTO platform_users (name, email, role) VALUES ($1, $2, $3)
ON CONFLICT (email) DO NOTHING RETURNING *;

-- name: SetPassword :execrows
UPDATE platform_users SET password_hash = $2 WHERE id = $1 AND status = 'invited';

-- name: SetPendingMFA :execrows
UPDATE platform_users SET mfa_secret = $2, mfa_key_id = $3 WHERE id = $1 AND status = 'invited';

-- name: Activate :execrows
UPDATE platform_users SET status = 'active', mfa_enabled_at = sqlc.arg(at)::timestamptz, mfa_last_step = $2,
    last_login_at = sqlc.arg(at)::timestamptz, failed_count = 0, lock_count = 0, locked_until = NULL
WHERE id = $1 AND status = 'invited' AND password_hash IS NOT NULL;

-- name: ResetToInvited :exec
UPDATE platform_users SET status = 'invited', password_hash = NULL, mfa_secret = NULL, mfa_key_id = NULL,
    mfa_enabled_at = NULL, mfa_last_step = 0, failed_count = 0, lock_count = 0, locked_until = NULL
WHERE id = $1;

-- name: UseMFAStep :execrows
UPDATE platform_users SET mfa_last_step = $2 WHERE id = $1 AND mfa_last_step < $2;

-- name: RecordFailure :one
UPDATE platform_users SET
    failed_count = CASE WHEN failed_count >= 4 THEN 0 ELSE failed_count + 1 END,
    lock_count = CASE WHEN failed_count >= 4 THEN lock_count + 1 ELSE lock_count END,
    locked_until = CASE WHEN failed_count >= 4
        THEN sqlc.arg(at)::timestamptz + interval '15 minutes' * power(2, least(lock_count, 6))
        ELSE NULL END
WHERE id = $1 AND (locked_until IS NULL OR locked_until <= sqlc.arg(at)::timestamptz)
RETURNING *;

-- name: ClearFailures :execrows
UPDATE platform_users SET failed_count = 0, lock_count = 0, locked_until = NULL
WHERE id = $1 AND status = 'active' AND (locked_until IS NULL OR locked_until <= sqlc.arg(at)::timestamptz);

-- name: SetLastLogin :exec
UPDATE platform_users SET last_login_at = sqlc.arg(at)::timestamptz WHERE id = $1;

-- name: AddRecoveryCode :exec
INSERT INTO platform_recovery_codes (user_id, code_hash) VALUES ($1, $2);

-- name: UseRecoveryCode :execrows
UPDATE platform_recovery_codes SET used_at = sqlc.arg(at)::timestamptz
WHERE user_id = $1 AND code_hash = $2 AND used_at IS NULL;

-- name: RecoveryCodesLeft :one
SELECT count(*) FROM platform_recovery_codes WHERE user_id = $1 AND used_at IS NULL;

-- name: DeleteRecoveryCodes :exec
DELETE FROM platform_recovery_codes WHERE user_id = $1;

-- name: CreateInvite :exec
INSERT INTO platform_invites (user_id, token_hash, invited_by, expires_at) VALUES ($1, $2, $3, $4);

-- name: RevokeInvites :exec
UPDATE platform_invites SET revoked_at = sqlc.arg(at)::timestamptz
WHERE user_id = $1 AND accepted_at IS NULL AND revoked_at IS NULL;

-- name: OpenInvite :one
SELECT id, user_id FROM platform_invites
WHERE token_hash = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > sqlc.arg(at)::timestamptz;

-- name: AcceptInvite :execrows
UPDATE platform_invites SET accepted_at = sqlc.arg(at)::timestamptz
WHERE id = $1 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > sqlc.arg(at)::timestamptz;

-- name: Names :many
SELECT id, name FROM platform_users WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: LockOwners :many
SELECT id FROM platform_users WHERE role = 'owner' AND status = 'active' ORDER BY id FOR UPDATE;

-- name: SetRole :exec
UPDATE platform_users SET role = $2 WHERE id = $1;

-- name: SetStatus :exec
UPDATE platform_users SET status = $2 WHERE id = $1;

-- name: Unlock :exec
UPDATE platform_users SET failed_count = 0, lock_count = 0, locked_until = NULL WHERE id = $1;

-- name: TeamSecurity :one
SELECT count(*) FILTER (WHERE status = 'active' AND mfa_enabled_at IS NULL)::integer AS without_mfa,
    count(*) FILTER (WHERE status = 'active' AND role = 'owner' AND coalesce(last_login_at, created_at) < sqlc.arg(unused_since)::timestamptz)::integer AS unused_owners
FROM platform_users;

-- name: ActiveEmails :many
SELECT email::text FROM platform_users WHERE status = 'active' AND role = ANY(sqlc.arg(roles)::text[]) ORDER BY email;
