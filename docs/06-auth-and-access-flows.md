# 06 — Auth & Access Flows

Covers two sensitive flows: **SaaS-admin impersonation** (consent-based) and
the **approval-gated tenant-admin password reset**. Both touch privileged
accounts, so every step here is **audited** (DPDP).

---

## 1. SaaS Admin impersonation (consent-based)

The SaaS admin can log in *as* a tenant admin — or any user in a tenant — **only
when that account (or the tenant) has granted permission**. It exists for
support/debugging, not routine access.

### Rules

- **Consent required.** Impersonation is **off by default**. A tenant admin (or
  a user) must toggle *"Allow platform support to access my account"* — a
  per-account consent flag, revocable anytime.
  - Optionally: tenant admin grants consent **on behalf of** a staff user for a
    bounded window ("allow support for 24h").
- **Time-boxed.** An impersonation session lasts **30 minutes** and auto-ends
  (G1, decided in step 09).
- **Scoped.** **Read-only by default**; "allow changes" is a separate tick, and a
  reason is required. Even with changes allowed, the SaaS admin acts with that
  user's permissions — no more — and can never accept terms, change consent,
  confirm a password or reach the platform console with that session.
- **No secrets exposed.** Impersonation never reveals the user's password; it
  mints a short-lived impersonation token instead.
- **Visible.** A persistent banner — *"Support session active: SaaS admin acting
  as <user>"* — shows on every screen for the whole session.
- **Re-auth to start.** The SaaS admin re-enters their own credentials / MFA
  before an impersonation session begins.
- **Fully audited.** Who impersonated whom, when, from where, for how long, and
  every sensitive action taken during it — written to both the platform audit
  log and the tenant's audit log.
- **DPDP note.** Patient data viewed during support access is still processing;
  the consent + audit trail is what keeps it lawful.

### Flow (happy path)

```
SaaS admin → selects tenant/user → account has consent=ON
          → re-auth (MFA) → one-time code (60 s) → hospital page trades it for a session (TTL 30m)
          → SaaS admin lands in tenant UI with "support session" banner
          → acts (scoped to that user's permissions)
          → session ends (manual "Exit" or TTL) → audit entry closed
```

If `consent=OFF`: the action is **blocked**; the SaaS admin may send the tenant
a request to enable support access (never a silent override).

---

## 2. Tenant-admin password reset (approval-gated, 5-minute window)

A tenant **admin** account cannot self-reset freely. Because it's the most
privileged account in a hospital, a reset must be **approved by the SaaS admin**,
which opens a short, tightly controlled reset window. This is your described
flow, formalized.

> Scope note: this gated flow is for the **Tenant Superadmin** account. Ordinary
> staff users can use a normal self-service OTP reset (no SaaS approval) unless
> you want the same gate for them too — a config choice.

### State machine

```
IDLE
 └─(admin clicks "Forgot password") → REQUESTED
     └─(SaaS admin reviews)
         ├─ reject → IDLE (admin notified)
         └─ approve → WINDOW_OPEN  (5-min countdown starts)
             └─(within 5 min) admin enters email/WhatsApp → OTP_SENT
                 └─ admin enters correct OTP → RESET_ALLOWED
                     └─ admin sets new password → CAPTCHA_CHALLENGE
                         └─ solves arithmetic captcha → submit
                             └─ password changed → DONE (login with new pwd)
             └─(5 min elapse at any point) → EXPIRED → back to IDLE
```

### Step-by-step

1. **Request.** On the login page the tenant admin clicks *Forgot password*.
   Instead of an immediate email, the system creates a **reset request** and
   notifies the SaaS admin. The admin sees *"Your request was sent to platform
   support."*
2. **SaaS admin decision.** In the platform console the SaaS admin sees pending
   reset requests and **approves** (or rejects). Approval **opens a 5-minute
   window** bound to that request (a one-time, 5-min-TTL token).
3. **Window opens.** The tenant admin (notified) enters the reset flow. They
   provide their registered **email or WhatsApp number**.
4. **OTP.** The system sends a **6-digit OTP** to that channel (short expiry,
   limited attempts). Admin enters it; on match → proceed. On too many wrong
   tries → window invalidated.
5. **Reset page.** A *set new password* page opens (enforces password policy:
   length, complexity, not a recent password).
6. **Captcha modal.** On submit, a modal shows a **human-verification arithmetic
   question** (e.g. "What is 7 + 4?"). The admin answers.
7. **Finalize.** Correct answer + submit → **password is changed**, the window
   token is consumed, all existing sessions for that account are invalidated.
8. **Login.** The tenant admin signs in with the new password.

If the **5-minute window elapses** at any step, the whole flow expires and the
admin must request again (new SaaS approval).

### Why each guard exists

| Guard | Purpose |
|-------|---------|
| SaaS-admin approval | Stops unauthorized reset of the most powerful tenant account; a human gate on a high-value target. |
| 5-min window (one-time token) | Narrow the attack window; a leaked link/approval is useless after 5 min. |
| OTP to email/WhatsApp | Proves control of the registered contact — real possession factor. |
| Arithmetic captcha | Blocks automated/bot submission of the final step. |
| Session invalidation on change | If the account was compromised, the attacker's sessions die at reset. |
| Full audit | Every request, approval, OTP send, and change recorded. |

### Security refinements worth adding (recommended)

These keep your flow but close gaps:

- **Rate-limit** reset requests with **exponential backoff** (detailed in
  [§2.1](#21-reset-rate-limiting--exponential-backoff)) so the SaaS admin isn't
  spammed and the OTP channel isn't abused.
- **Bind the window to one browser/device** (store the token in the session that
  started it) so an approval can't be hijacked on another machine. The 5-minute
  reset window is only usable from the device/session that initiated the
  request.
- **Verify the email/WhatsApp matches the account on file** — don't let the user
  type an arbitrary channel; use the registered one (or let them pick among
  pre-registered channels). This prevents redirecting the OTP elsewhere.
- **Notify the account's backup contact** ("a password reset just completed") so
  the real owner learns of any reset they didn't do.
- **Prefer a real captcha** (hCaptcha/Cloudflare Turnstile) over arithmetic for
  the public-facing step if bot abuse grows — the arithmetic modal is fine for
  v1 and inside the gated window.
- **OTP hygiene**: 5–10 min OTP expiry, max 5 attempts, single use, hashed at
  rest.

### 2.1 Reset rate limiting — exponential backoff

To stop reset-request abuse, each tenant-admin account has a **per-account,
per-day** cooldown that **doubles** after every request.

- **1st request of the day:** allowed immediately.
- After it, the next request is blocked until a cooldown elapses, and the
  cooldown **doubles each time**: **5 min → 10 → 20 → 40 → 80 → …**
- The cooldown is **per account** (not per IP alone), so switching networks
  doesn't bypass it.
- **Daily reset:** at the start of a new calendar day (in the **tenant's
  timezone**), the backoff resets to 0 — the next request starts again at the
  5-minute step.

```
Day (tenant tz)
 req #1  ──▶ allowed              next allowed after +5m
 req #2  ──▶ (after 5m) allowed   next allowed after +10m
 req #3  ──▶ (after 10m) allowed  next allowed after +20m
 req #4  ──▶ (after 20m) allowed  next allowed after +40m
 …                                (doubles each time)
 ── midnight (tenant tz) ──▶ counter resets → back to +5m
```

**State tracked** per account: `reset_attempts_today`, `next_allowed_at`,
`day_key` (tenant-local date). On each request: if `now < next_allowed_at` →
reject with *"try again in N min"*; else allow, then set
`next_allowed_at = now + 5m * 2^(attempts)` and increment `attempts`. If
`day_key` changed → reset `attempts=0` first.

> Note: the backoff gates **requesting** a reset. It is independent of the
> **5-minute reset window** (which is the time to *complete* a reset once the
> SaaS admin approves).

### Audit events to record

`reset.requested`, `reset.approved` / `reset.rejected` (by which SaaS admin),
`reset.window_opened`, `otp.sent`, `otp.verified` / `otp.failed`,
`captcha.passed`, `password.changed`, `sessions.invalidated`, `reset.expired`,
`reset.rate_limited`.

---

## 3. Single active session per account

An account can be logged in from **only one device/session at a time**.
A new login **evicts** the previous one ("last login wins").

### Behavior

- On successful login, the system records the account's **current session id**
  (and device info) in a session store (Redis).
- If the same account logs in elsewhere, the **old session is immediately
  invalidated** — the previous device is signed out on its next request and
  shown *"You were signed out because this account logged in on another
  device."*
- Only one session id is ever valid per account at a moment.

### How it works

- Store `active_session_id` per user in Redis (keyed by user id).
- Each request's token carries its session id; middleware checks it **equals**
  the stored `active_session_id`. Mismatch → 401 + sign-out.
- New login overwrites `active_session_id` → the old token no longer matches →
  old device is kicked on its next call (near-realtime).

### Notes & trade-offs

- **Purpose:** prevents credential sharing and limits a stolen credential to one
  live session.
- **Trade-off:** a user working on two devices will keep kicking themselves.
  This is acceptable (even desirable) for hospital accounts, but confirm it
  should apply to **all roles** or only to privileged ones (superadmin/admin).
  Recommended default: **applies to all tenant accounts**; make it a per-tenant
  setting if some hospitals need shared/multi-device logins.
- **Not the same as the reset device-binding** (§2) — that binds one reset flow;
  this binds the whole login session.

---

## 4. Realtime tenant suspension / blocking (SaaS admin superior access)

The SaaS admin can **suspend or block any tenant in realtime**, instantly
cutting off all of that tenant's users.

### Behavior

- SaaS admin sets `Tenant.status = suspended | blocked` from the platform
  console.
- **Effect is immediate:** every active session belonging to that tenant is
  invalidated at once, and new logins for the tenant are refused with a clear
  message (e.g. *"This hospital's access is temporarily suspended. Contact
  support."*).
- **Reactivate** restores access without data loss.

### How it works (realtime enforcement)

- **Request middleware** resolves the tenant (from the subdomain, Doc 05) and
  checks `Tenant.status` on every request — a suspended tenant is blocked even
  mid-session.
- To make it instant (not wait for a cache to expire): on suspend, the action
  **purges that tenant's sessions** from the Redis session store and sets a
  short-TTL `tenant:status` cache so middleware sees the change within seconds.
- Optional: push a live sign-out to connected clients (WebSocket/SSE) so open
  browser tabs drop immediately rather than on next request.

### Levels

| Action | Effect | Data |
|--------|--------|------|
| **Suspend** | Access frozen; all sessions cut; logins refused. Reversible. | Preserved. |
| **Block** | Harder stop (e.g. severe ToS/payment breach); same cut-off. | Preserved; may precede offboarding. |
| **Reactivate** | Normal access restored. | Intact. |

### Guardrails & audit

- Only the **SaaS admin** has this power; it never belongs to any tenant role.
- Every suspend/block/reactivate is **audited** (which SaaS admin, when, reason).
- Tenant superadmin is **notified** of a suspension and the reason where
  appropriate.
- Consider a **grace/notice** path for payment issues (warn → suspend) vs an
  **immediate** path for abuse/security — a policy choice, not a code one.

### Related audit events

`tenant.suspended`, `tenant.blocked`, `tenant.reactivated`,
`session.evicted` (single-session), `session.purged` (suspension).
