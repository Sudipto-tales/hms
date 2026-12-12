# 09 — Access requests: approval-gated admin reset, persona (support) access (module P4)

## Purpose
This step delivers the two support tools that touch the most sensitive accounts:
1. **Tenant Admin password reset**, only after platform approval, within a 5-minute window.
2. **Persona access**: the HMS team views a hospital as one of its users, only with consent, for a limited time, read-only by default, and audited on both sides.

Design: [Doc 06 §1–2](../06-auth-and-access-flows.md), [Doc 08 §8](../08-platform-console.md).

**Depends on:** 04 (tenant login), 02 (re-auth), platform channel (G8) for the OTP.
**Gaps to decide first:** G1 (persona rules), G10 (persona hand-off).

## What we build

### Migrations
| File | Tables |
|---|---|
| `000017_access_requests` | `access_requests` (type reset/persona, tenant, target user, status, window_expires_at, bound_session, decided_by, reason), `reset_backoff` (user, attempts_today, next_allowed_at, day_key), `persona_consents` (user or tenant-wide, granted_by, expires_at), `persona_sessions` |

### Reset flow (state machine from Doc 06 §2)
`requested → approved (5-min window, bound to the requesting browser session) → otp_sent → otp_ok → password_set (+ arithmetic captcha) → done`.
Any step after 5 minutes → `expired`.

- Backoff: 5 → 10 → 20 → 40 min …, reset at midnight in the tenant's time zone.
- The OTP goes **only** to the registered email or phone, through the **platform** channel. 6 digits, hashed, 5 tries.
- On success: all of the user's sessions end, and the backup contact is told.

### Persona flow (G10)
1. Consent is set in the hospital app (account settings) or given for a staff user by the Tenant Admin (with a time limit).
2. In the console: reason + re-auth → `POST /api/v1/platform/persona` → one-time code (60 s).
3. A new tab opens `<slug>.<domain>/persona?code=…` → `POST /api/v1/app/persona/redeem` → `hms_ts` cookie with `persona=true`, `read_only` (default), TTL 30 min.
4. Read-only enforcement: a middleware rejects every non-GET while `read_only`.
5. A banner shows on every screen. Exit or the time limit ends the session.
6. Audit entries are written to both logs.

### Screens
- **Hospital app:** Forgot password (Tenant Admin → "sent to platform support"); the reset pages (OTP, new password, captcha popup); a consent toggle in account settings.
- **Console:** Access Requests inbox with a Password resets tab (approve with a live 5:00 countdown, reject with a reason) and a Persona tab (start, active sessions, end); Start persona on Hospital details → Users.

## How (in order)
1. Tables + backoff logic + tests (doubling, midnight reset in the tenant time zone).
2. Reset state machine + window bound to the session + OTP + captcha + session purge.
3. Consent model + persona code exchange + read-only middleware + banner.
4. Audit on both sides. Tests: no consent → blocked; read-only blocks POST; expiry.

## Client demo
1. Sun's admin clicks Forgot password. In the console the request appears, and Owner approves it (countdown starts). The admin gets the OTP, sets a password, answers "7 + 4", and logs in. The old session is gone.
2. A second request straight away → "try again in 5 min".
3. Persona without consent → blocked. Sun's admin enables consent → Support starts a 30-min read-only session with the banner; trying to save fails. Sun's audit log shows the session.

## Done when
- [x] All reset and persona state changes have tests, including expiry at every step.
- [x] Approval used from a different browser fails.
- [x] Persona sessions can't call any `/platform/*` route, and the realm can't be escalated.

## Notes / decisions
**09 built 2026-12-12 (auto mode), `make check` green.** G1 and G10 taken as proposed.
- **Migration 000019_access_requests** (not 17: numbers moved on): `access_requests` (reset only), `reset_backoff` (keyed by the typed email's hash, so unknown emails back off the same way), `persona_consents`, `persona_sessions` (code hash, then session hash).
- **Code:** all in `internal/hospitalauth` (it owns `users`): `reset.go`, `persona.go`. Hospital routes `POST /app/auth/reset/{request,status,send,code,password}` (public, need the `hms_tr_<tenant>` cookie, path `/api/v1/app/auth/reset`), `POST /app/persona/redeem`, `GET/PUT /app/account/support-access`. Console `GET /access/resets`, `POST /tenants/{id}/resets/{req}/{approve,reject}`, `GET /access/personas`, `POST /tenants/{id}/personas` (→ `{url, seconds}`), `POST /tenants/{id}/personas/{s}/end`, `POST /tenants/{id}/admins/{user}/ask-consent`. The admins list carries `support`, `supportUntil`.
- **Persona session** = the normal `hms_ts_` cookie; `principal()` falls back to `persona_sessions` when Redis has no such session. `Principal.Persona` is set; the Guard refuses non-GET unless `.Leaving()` (sign-out) and refuses `.Own()` routes always (terms, consent, forget device). Every tenant audit row written during it carries `supportSession`/`supportBy` (`audit.Support`). **New write routes:** decide whether they are `.Own()` (anything about the person's own account or credentials).
- **Reset:** pending 24 h; window 5 min from approval; code to the email on file only (platform mailer); 5 tries; password then sum, the password is sent again with the answer and never stored; success ends sessions, forgets trusted devices, emails the user and other admins.
- Frontend: hospital `auth/ForgotPage.tsx` (plain fetch: the session provider empties react-query's cache when nobody is signed in), `auth/PersonaPage.tsx`, `account/SupportAccessPage.tsx`, `PersonaBar` in `HospitalShell.tsx`; console `modules/platform/access/` (Access Requests page, `SupportCard` + persona dialog on the hospital's Users tab).
