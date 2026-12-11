# 10 — System Architecture, Domains & Platform Admin Login

> Scope: **hospitals only** for now (clinic / medical shop designed in Doc 08, built later).
> Target: 20 hospitals on one VPS ([implementation/00](./implementation/00-system-requirements.md)).

## 1. Domains

| Host | Serves | Notes |
|------|--------|-------|
| `hms.com` (+ `www` → redirect) | Public landing page | Placeholder for now: a static page that says **"Welcome to HMS"**. Real design later. |
| `api.hms.com` | Go API (Chi) | The only backend. No pages. |
| `admin.hms.com` | **Platform Console** (React) | Superadmin and HMS team. |
| `<slug>.hms.com` | **Hospital app** (React) | One subdomain per hospital, e.g. `sun.hms.com`. |

**Reserved slugs** (can never be a hospital subdomain): `www api admin app mail smtp status docs help
support cdn static assets dev staging test demo`. Stored in platform settings so more can be added.

All four are served by one Caddy container on the VPS: wildcard certificate for `*.hms.com`
(DNS challenge) plus `hms.com`.

## 2. Shape of the system

```
 hms.com            admin.hms.com          sun.hms.com / moon.hms.com
 (static page)      (React: console)       (React: hospital app)
        \                 |                     /
         \                |  HTTPS, cookies    /
          └───────── Caddy (TLS, static files) ┘
                          │
                    api.hms.com
          ┌───────────────▼────────────────┐
          │  Go API — modular monolith      │
          │  middleware chain per request:  │
          │  CORS/origin → realm → session  │
          │  → tenant status → permission   │
          │  → module gate → audit          │
          │  modules: platform, tenant,     │
          │  auth, rbac, patients, opd, …   │
          └──┬──────────────┬──────────┬────┘
             │              │          │ enqueue
        PostgreSQL        Redis     Go worker (Asynq)
        (RLS, tenant_id)  sessions,  emails/SMS, PDFs,
                          cache,     provisioning, backups
                          queues
                                     Object storage: files, backups
```

### 2.1 Two realms, one API

| Realm | Comes from | Users table | Routes |
|-------|------------|-------------|--------|
| **platform** | `Origin: https://admin.hms.com` | `platform_users` | `/api/v1/platform/*` |
| **tenant** | `Origin: https://<slug>.hms.com` | `users` (with `tenant_id`) | `/api/v1/app/*` |

- A platform session can never call `/api/v1/app/*` and a tenant session can never call `/api/v1/platform/*`.
  The only bridge is **persona access** (Doc 06 §1), which mints a separate, audited, time-limited tenant session.
- Separate cookies per realm (§3.4), so being logged into both in one browser never mixes them.

### 2.2 How the API knows the hospital

The API lives on its own host, so the `Host` header is always `api.hms.com`.

1. Read the browser's `Origin` header (set by the browser, not by page code).
2. `<slug>.hms.com` → look up the tenant by slug (cached in Redis) → must exist and be active.
3. After login, the session's `tenant_id` **must equal** the tenant from the Origin. Mismatch → 403.
4. The resolved `tenant_id` goes into the request context and into Postgres
   (`SET LOCAL app.tenant_id`) for row-level security.

### 2.3 CORS and cookies

- Allowed origins: `https://admin.hms.com` and `https://<existing-slug>.hms.com` (checked against the tenant cache).
  Everything else gets no CORS headers. `Access-Control-Allow-Credentials: true`.
- All subdomains of `hms.com` are the **same site**, so cookies with `SameSite=Strict` still work
  between `admin.hms.com` and `api.hms.com`.
- CSRF: `SameSite=Strict` + Origin allow-list + every state-changing request must send JSON
  (`Content-Type: application/json`), which forces a CORS preflight.

## 3. Platform admin login (admin.hms.com)

### 3.1 First-time setup of an account

```
Owner adds member (name, email, role)          ← very first Owner is created by a CLI
        │                                         command on the server: `hms platform:create-owner`
        ▼
Invite email with one-time link (valid 24 h, single use)
        ▼
Set password  (min 12 chars, checked against breached-password list)
        ▼
Set up authenticator app: scan QR (TOTP, 6 digits, 30 s)
        → enter a code to confirm
        ▼
Show 10 recovery codes once (download / copy) → must tick "I saved them"
        ▼
Account active → goes to Dashboard
```

### 3.2 Every sign-in

```
admin.hms.com/login
  ┌───────────────────────────────┐
  │ 1. Email + password           │  POST /api/v1/platform/auth/login
  └──────────────┬────────────────┘
        wrong ───┤ generic "Email or password is incorrect" (never says which)
                 │ counts toward rate limit (§3.3)
        right ───▼ server returns a short-lived "MFA pending" ticket (5 min, Redis)
  ┌───────────────────────────────┐
  │ 2. 6-digit authenticator code │  POST /api/v1/platform/auth/mfa
  │    (or a recovery code)       │
  └──────────────┬────────────────┘
        wrong ───┤ 5 wrong codes → ticket burned, back to step 1
        right ───▼
  3. Create session
     - new random session id stored in Redis (data: user, role, ip, device, times)
     - any previous session of this user is ended ("last login wins", Doc 06 §3)
     - set cookie, write audit event platform.login.success, email "new sign-in" alert
       if device/IP is new
        ▼
  4. Dashboard
```

Recovery code used → that code is spent, the user is told how many remain, Owner is notified.
Lost phone and no recovery codes → another Owner resets MFA (audited); a lone Owner uses the
server CLI `hms platform:reset-mfa`.

### 3.3 Protection

| Rule | Value |
|------|-------|
| Rate limit per IP | 10 login attempts / 15 min |
| Rate limit per account | 5 failed attempts → locked 15 min, then doubles (15 → 30 → 60 min); Owner can unlock |
| MFA | **required** for every platform user, no way to turn it off |
| Password storage | Argon2id |
| Idle timeout | 15 min without activity → session ends, back to login |
| Absolute timeout | 12 h → must sign in again |
| Re-auth | Password + code again before: changing receiving accounts, plans/prices, team roles, persona access, deactivating a hospital |
| One session per account | New login ends the old one; old tab shows "signed out because this account signed in elsewhere" |
| Optional (later) | IP allow-list for the console; passkeys (WebAuthn) as second factor |

### 3.4 Session mechanics

- **Server-side sessions in Redis, not JWT.** Decided 2026-12-09 (replaces "JWT" in Doc 04):
  one-session-per-user, instant logout, idle timeout and instant suspension all need a central
  session store anyway, and an opaque id is simpler and revocable.
- Cookie: `hms_ps` (platform session), set by `api.hms.com`, host-only,
  `Secure; HttpOnly; SameSite=Strict; Path=/api/v1/platform`. Tenant sessions use a different cookie
  (`hms_ts`, `Path=/api/v1/app`).
- Each request: cookie → Redis lookup → check not idle > 15 min, not past 12 h, still the user's
  active session, user still active → slide the idle timer.
- Logout: delete the Redis key, clear the cookie, audit `platform.logout`.
- The console calls `GET /api/v1/platform/auth/me` on load to know who is signed in and their role.

### 3.5 Audit events

`platform.login.success`, `platform.login.failed`, `platform.mfa.failed`, `platform.account.locked`,
`platform.recovery_code.used`, `platform.session.evicted`, `platform.session.idle_timeout`,
`platform.logout`, `platform.reauth`, `platform.mfa.reset`. Each with user, IP, device, time.

### 3.6 API endpoints

| Method + path | Purpose |
|---------------|---------|
| `POST /api/v1/platform/auth/login` | email + password → MFA ticket |
| `POST /api/v1/platform/auth/mfa` | ticket + code → session cookie |
| `POST /api/v1/platform/auth/logout` | end session |
| `GET /api/v1/platform/auth/me` | current user, role, permissions |
| `POST /api/v1/platform/auth/reauth` | password + code → marks session "re-authed" for 5 min |
| `POST /api/v1/platform/invites/accept` | invite token + password → MFA setup |
| `POST /api/v1/platform/mfa/setup` / `confirm` | QR secret, confirm first code, return recovery codes |

### 3.7 Tables

| Table | Key fields |
|-------|------------|
| `platform_users` | id, name, email (citext, unique), password_hash, role, status (invited/active/locked/disabled), mfa_secret (encrypted), mfa_enabled_at, failed_count, locked_until, last_login_at |
| `platform_recovery_codes` | user_id, code_hash, used_at |
| `platform_invites` | email, role, token_hash, expires_at, accepted_at, invited_by |
| `platform_audit_log` | at, user_id, action, target_type, target_id, ip, user_agent, details (jsonb) — insert-only |

## 4. Platform Console — features (hospital-only)

**Before the first hospital goes live**
1. Sign in (§3) · 2. Hospitals list (search, filter, grid/list, active switch with reason, realtime cut-off)
3. New hospital wizard (basics → subdomain → plan → modules → theme → hospital admin → review → provision)
4. Hospital details (overview, user counts, modules, theme, subscription, security, activity, internal notes)
5. Plans & modules · 6. Subscriptions · 7. Payments (proof verification, maker–checker over ₹50,000)
8. Receiving accounts · 9. Audit log

**Soon after**: 10. Access requests (reset approval, persona access) · 11. Platform team & roles · 12. Dashboard

**Later**: announcements, platform settings, payment gateway, system map and alerts.

The console never shows patient records — counts only (DPDP).

## 5. Build order

1. Platform foundation + **platform login** (§3) + platform audit log
2. Hospital/branch/department tables, tenant resolver (§2.2), row-level security
3. Plans & modules → New hospital wizard + provisioning → Hospitals list & details
4. Tenant (hospital) login and roles
5. Subscriptions → Payments → Access requests → Dashboard
6. Hospital modules: Patients → OPD/appointments → EMR & prescriptions → Billing → IPD → Lab, Pharmacy
