# 02 — Platform login, team accounts, platform audit (module F1)

## Purpose
Everything in the Platform Console sits behind this login. It is the first real feature, and it
sets up the building blocks every later module reuses:
- the session middleware,
- encryption of secrets,
- the audit writer,
- the outgoing-email service.

Design: [Doc 10 §3](../10-system-architecture.md#3-platform-admin-login-adminhmscom).

**Depends on:** 01 (local stack running).
**Gaps to decide first:** G3 (path prefix), G8 (platform email channel), G9 (encryption key), G17 (audit design).

## What we build

### Migrations (`backend/migrations/`)
| File | Tables |
|---|---|
| `000002_platform_users` | `platform_users`, `platform_recovery_codes`, `platform_invites` |
| `000003_platform_audit` | `platform_audit_log` (insert-only, monthly partitions, hash chain) |

### Go packages
| Package | Job |
|---|---|
| `internal/crypto` | Envelope encryption (AES-GCM): `Seal(plain) → (ciphertext, key_id)` and `Open(...)` |
| `internal/session` | Redis sessions: create, look up, slide the idle timer, end, "one active session per user", re-auth flag |
| `internal/audit` | `audit.Platform(ctx, action, target, details)`, which writes one row and computes the hash chain |
| `internal/mailer` | Platform email sender (SMTP; Mailpit locally) + templates (invite, new sign-in) |
| `internal/platformauth` | Login, MFA, invites, recovery codes, re-auth, handlers |
| `cmd/hms` (CLI) | `hms platform:create-owner`, `hms platform:reset-mfa` |

### API (`/api/v1/platform/…`)
| Endpoint | Does |
|---|---|
| `POST auth/login` | email + password → MFA ticket (Redis, 5 min) |
| `POST auth/mfa` | ticket + TOTP or recovery code → session cookie `hms_ps` |
| `POST auth/logout` | end the session |
| `GET auth/me` | the signed-in user, role, permissions |
| `POST auth/reauth` | password + code → session marked "re-authed" for 5 min |
| `POST invites/accept` | invite token + password → start MFA setup |
| `POST mfa/setup`, `POST mfa/confirm` | QR secret → confirm the first code → 10 recovery codes |
| `GET/POST team` | list and invite members (Owner only; the full screen comes in step 10) |

### Middleware (reused by every later step)
`realm(platform)` → `session` → `requireRole(...)` → `requireReauth` (only on sensitive routes) → `audit`.

### Screens (frontend, the `admin` app)
Login → MFA code → (first time) set password → scan QR → save recovery codes → empty Dashboard
with "Signed in as …" and Sign out.

## How (in order)
1. Write migrations 000002–000003. Run `make migrate-up`.
2. Set up sqlc for these tables (`backend/sqlc.yaml`, queries in `internal/platformauth/queries.sql`).
3. Build `internal/crypto` with unit tests (round-trip, wrong key fails, rotation reads the old `key_id`).
4. Build `internal/session` on Redis with tests: idle timeout, absolute timeout, a second login evicts the first.
5. Build `internal/audit` and `internal/mailer` (Mailpit in dev).
6. Hash passwords with Argon2id. Check new passwords against a breached-password list (a k-anonymity API, or a local top-100k list).
7. Implement TOTP (`pquerna/otp`). Store recovery codes hashed.
8. Rate limits in Redis: 10 attempts per IP per 15 min; per account, lock for 15 min after 5 failures, doubling each time.
9. Write the CLI `hms platform:create-owner`.
10. Frontend: set up React Router + a TanStack Query API client (`credentials: 'include'`), Tailwind with the demo's tokens, `lucide-react`, i18n, and the **shared component kit and `AppShell`** from the demo ([Doc 12 §1](../12-demo-design-review.md#1-design-system-to-carry-into-the-react-app)): sidebar, top bar, badges, tiles, tables, modals, toasts, dark mode. Build the login, MFA and invite pages with it.
11. Integration tests: the full login, the wrong-code path, the lock, the eviction.

## Client demo
1. Create the first Owner with the CLI.
2. Log in at `admin.localhost:5173` with a password and an authenticator-app code.
3. Log in again in another browser: the first one shows "signed out because this account signed in elsewhere".
4. Invite a Finance member → the invite email appears in Mailpit → they set a password and MFA → they log in.
5. Open pgweb: `platform_audit_log` holds every one of those events.

## Done when
- [x] Every row in the API table works and has an integration test.
- [x] The idle timeout (15 min) and absolute timeout (12 h) are proven by tests with a fake clock.
- [x] No secret (password, TOTP secret, recovery code) is stored in plain text.
- [x] The audit hash chain check passes. Changing a row by hand makes it fail.
- [x] `make test` and `make lint` pass.

## Notes / decisions

- 2026-12-11: 02a (backend) built. Tests: `internal/platformauth/api_test.go`.
- Add routes only with `access.Router.Handle(method, path, rule, handler)`. Read bodies only with `httpx.Decode`.
- **For 02b:** errors are `{"error":{code, message, fields}}`. `401` codes: `not_signed_in`,
  `idle_timeout`, `session_expired`, `signed_in_elsewhere`, `bad_credentials`, `ticket_expired`, `bad_code`.
  `403 reauth_required` → ask for password and code, `POST auth/reauth`, then retry.
- Sign-in: `auth/login` → `{ticket}` → `auth/mfa` → `{user, permissions, recoveryCodesLeft?}`.
- Invite page is `/invite#<token>`: `invites/accept` → `{ticket}` → `mfa/setup` → `{secret, url, qr}`
  (`qr` is a ready image) → `mfa/confirm` → signed in, with `recoveryCodes` shown once.
- Don't poll the API on a timer: every call restarts the 15-minute idle clock.
- The console works only at `admin.localhost:5173`; other origins get `403 wrong_origin`.
- The worker checks the audit chain and adds partitions at 2 am India time.
- 2026-12-11: 02b (screens) built. Tests: `frontend/src/**/*.test.ts(x)`; `src/test/server.ts` stands in for the API.
- **Frontend, for later steps:** calls go through `platform.get/post/…` (`modules/platform/api.ts`), which handles
  an ended session and `reauth_required` by itself. Forms use `useSubmit` + `Field`/`Modal` from `src/ui`. A new console page = a lazy
  `<Route>` in `ConsoleApp.tsx` + a menu entry in `ConsoleShell.tsx` (`needs` = permission). Text goes in `i18n/en.ts`.
- New npm package → `docker compose restart web`.
