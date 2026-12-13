# 04 — Hospital login, staff accounts, roles and permissions (module F3)

## Purpose
This step lets people **inside** a hospital sign in. The Tenant Admin can then create staff and
decide exactly what each person may do, at which branch. Every hospital module checks these
permissions, so this must exist before any of them.

Design: [Doc 05 §3–4](../05-saas-admin-and-tenant-administration.md), [Doc 06 §3](../06-auth-and-access-flows.md).

**Depends on:** 03.
**Gaps to decide first:** G7/G25 (tenant login rules: follow the demo), G20 (terms acceptance on first login), G31 (timeouts).
**Demo reference:** `demo/index.html` (sign-in), `demo/verify.html` (phone approval), Staff & Users and Roles screens in `demo/dashboard.html`.

## What we build

### Migrations
| File | Tables |
|---|---|
| `000006_tenant_users` | `staff` (employee: job type, department, contact; login optional), `users` (login: tenant_id, staff_id, email/phone, password_hash, status, security question hash, must_change_password), `user_invites`, `trusted_devices` (user, device hash, verified_at, expires_at = +30 days), `login_challenges` (QR/OTP/question, 2-min expiry, single use), `terms_acceptances` |
| `000007_rbac` | `permissions` (platform catalogue: key, module, label, sensitive), `roles` (tenant_id, name, is_system), `role_permissions`, `user_branch_roles` (user, branch, role) |
| `000008_tenant_audit` | `tenant_audit_log` (same shape as the platform audit log, RLS on) |

### Permission registry
Each Go module declares its permissions in code, e.g.
`rbac.Register("staff", "staff:create", "staff:read", …)`.
At startup the registry is synced to the `permissions` table. That is how "new modules add new
permissions to the picker automatically" (Doc 05 §4.2).

### Middleware
`session(tenant)` → `tenantMatchesSession` → `branchContext` (the `X-Branch-Id` header must be one
of the user's branches) → `require("appointment:create")`.

Permissions for a user + branch are cached in Redis and cleared when roles change.

### API (`/api/v1/app/…`)
| Area | Endpoints |
|---|---|
| Auth | `auth/login` → `ok` or `challenge_required` (Tenant Admin on an untrusted device), `auth/challenge/{qr,question,email,whatsapp}`, `auth/challenge/verify` (+ captcha for email/WhatsApp), `auth/challenge/{id}/status` (the browser polls while the phone approves), `auth/logout`, `auth/me` (user, branches, permissions per branch), `auth/forgot` (staff OTP self-reset), `invites/accept` |
| Phone approval | `GET verify/{token}` (shows account, device, place, time), `POST verify/{token}/otp`, `POST verify/{token}/deny` ("This wasn't me" → session blocked + Tenant Admin alerted) |
| Staff | `staff` CRUD, `staff/{id}/branches`, `staff/{id}/roles`, deactivate, force reset |
| Roles | `roles` CRUD, clone a system role, `permissions` (the picker list, filtered by the hospital's enabled modules) |
| Branches | `branches`, `departments` CRUD (Tenant Admin) |

### Screens (hospital app)
- Sign-in exactly as the demo: left panel with the hospital's branding and the three rules (staff: password only · admins: scan with your phone · trusted for 30 days); credentials → (Tenant Admin, new device) "Choose how to verify" → QR / security question / email or WhatsApp OTP + captcha → Welcome.
- Phone page `/verify/<token>` (mobile layout from `verify.html`).
- First login: accept terms.
- Header branch switcher.
- Staff list and form.
- Roles screen with the permission picker grouped by module.
- Branches and departments.
- Menus show only what the user's permissions allow.

## How (in order)
0. Build the trusted-device cookie (`hms_td`, signed, 30 days, bound to user + device hash) and the challenge state machine (2-min expiry, single use, 5 tries).
1. Copy the session and MFA code from step 02 into a shared `internal/auth` with realm-specific settings, instead of writing it twice.
2. Tables + permission registry + sync at startup.
3. Seed the system roles (Doc 05 §4.3) when a tenant is created. Hook into the step 03 create action for now; step 06 moves it into provisioning.
4. Write the guardrail tests:
   - a user without `role:assign` can't grant roles,
   - nobody can grant a permission the plan doesn't include (stubbed until step 05),
   - a role at Branch A gives nothing at Branch B,
   - the no-self-promotion rules of Doc 05 §4.4, one test each.
5. Staff invite: email (platform mailer) with a set-password link.
6. Frontend: a permission-aware `<Can perm="staff:create">` component and route guards.

## Client demo
1. In the console, create Sun Hospital. The Tenant Admin invite arrives in Mailpit.
2. The Tenant Admin sets a password, logs into `sun.localhost:5173`, scans the QR with a real phone, approves with the SMS/Mailpit code, and accepts the terms. A second login from the same browser skips the check; "Forget device" brings it back.
3. The Tenant Admin creates a "Reception Lead" role (add doctors, manage appointments) and invites Priya with it at the Main branch.
4. Priya logs in and sees only her screens. Calling a forbidden API directly returns 403.
5. Priya logs in on a second browser: the first session is signed out.

## Done when
- [x] Every API route declares its permission; a test lists routes that don't (and permissions not in the catalogue).
- [x] The branch-scoping tests pass.
- [x] Nobody can raise their own access or take over an Admin (Doc 05 §4.4).
- [x] Every role × every route is tested: allowed roles succeed, all others get 403 (`TestEveryRoleEveryRoute`).
- [x] The form and CRUD standard (Doc 14 §2.1) passes for staff, roles, branches and departments.
- [ ] Tenant Admin second check works with all four methods and is skipped on a trusted device for 30 days; staff follow the tenant setting.
- [x] "This wasn't me" blocks the attempt and alerts the Tenant Admin.
- [x] Every staff and role change is written to `tenant_audit_log`.

## Notes / decisions

**04a is built (Tenant Admin only); 04b adds the rest.** The second-check item stays open: email and QR work, SMS and WhatsApp come in 07. For later steps:
- **Routes:** `hospitalauth.Guard` protects every `/api/v1/app` route; a route not listed there fails `TestEveryRouteIsGuarded`. `.Early()` on an access rule lets it work before the terms are accepted.
- **Tests:** `apitest.Server.Admin(slug)` gives a signed-in hospital admin; `Server.Ahead` moves the clock; `Server.Mail` holds sent email.
- **Audit:** `audit.Tenant(ctx, tx, tenantID, event)`, in the same transaction as the change.
- **Cookies:** `hms_ts_<tenant id>` (session), `hms_td_<tenant id>` (trusted device), path `/api/v1/app`.
- **Frontend:** add pages to `MENU` in `modules/hospital/menu.ts`, with the module they belong to. `useMe`, `useHospital` are in `modules/hospital/session.ts`. Calls that need no sign-in use `doorApi`, or they would count as activity and hide the idle sign-out.
- **Session code** is shared by both apps: `lib/session.ts`, `lib/SessionProvider.tsx`.


## 04b scope (user's answers, 2026-12-13)
- **Sign-in:** username *or* email, one box ("Username or email"). Usernames: 3–40 of `a–z 0–9 . _ -`, no `@`, unique per hospital. Admins made at provisioning keep signing in by email.
- **First password:** the admin picks per person: **email a link** (needs an email; the person sets password + security question) or **print a slip** (temporary password shown once; they must set their own password and question at first sign-in, nothing else opens until then).
- **Staff:** employee record (job type, department, home branch, mobile, optional email, gender, joining date); a login is optional. Deactivate keeps history. Login actions: create, re-issue (new link or slip), disable, enable, sign out everywhere.
- **Roles:** system roles seeded per hospital (Doc 05 §4.3 + demo); Admin locked with every permission; system roles editable, not deletable; custom roles new or cloned, deletable when nobody holds them. Picker grouped by module; a module off on the plan can't be granted.
- **Branches:** a role is held at one branch or at every branch. The browser sends `X-Branch-Id`; a permission counts only from roles held there or everywhere. Header branch switcher when a person has more than one branch.
- **Guardrails:** Doc 05 §4.4, each with a test. Every staff and role change is in `tenant_audit_log`.

## 04c scope
Staff OTP self-reset (i09 end), password expiry (12a gap), staff support-access consent granted by the admin, "Request login from admin" and "Role pending" (staff who may add people but not assign roles), Account "Owner & security" + "Recent changes" cards (12c gap).

## As built (04b)
- **Permissions:** the catalogue and system roles are in `hospitalauth/perms.go`. A new module adds its keys there (with its module key) and uses `access.Can("x:y")`; `TestEveryRouteIsGuarded` refuses a key not in the catalogue. `SeedAllRoles` runs at API start, so older hospitals get new system roles.
- **Branch:** `hospitalauth.From(ctx).Branch` is the browser's branch (`X-Branch-Id`, checked). `p.Can(perm)` counts roles held there or everywhere; `p.CanAt(perm, branch)` for a record's own branch; `p.Everywhere(perm)`. Branch-owned records: check `CanAt` on the record's branch and answer 404 otherwise (see `employee()` in `staff.go`).
- **People:** every employee is a `users` row (`status 'none'` = no login, `employed`, `code` EMP-0001 by trigger). Later modules (doctors, HR) point at `users.id`.
- **Frontend:** `can(me, perm)` in `session.ts`; menu entries take `perm`. The branch is in `branch.ts`, sent by the API client. `ADMIN_PERMS` in `src/test/fixtures.ts` for test fixtures.
- **Tests:** `crew` in `hospitalauth/staff_test.go`: a hospital with plan, two branches, `hire(role, branch)` signs a real person in.

## As built (04c)
- **Staff reset:** "Forgot password" asks Staff or Admin. Staff path: a code at once, by the hospital's OTP channel (`notify`, template `password_reset`) or HMS email; unknown names, admins and people without a way to get a code walk the same steps with a Redis stand-in. Admin path unchanged (HMS approves).
- **Expiry:** Settings › Security "Password expiry (days)", default 90, 0 = never. Checked after the second check at sign-in; the person then chooses a new password (question kept).
- **Requests:** `requestLogin` on add, `POST /staff/{id}/login/request`, `role_pending` when the adder can't assign roles; admins get an email; giving the login or a role clears them.
- **Support access for staff:** an admin's own session only, 24 h or 7 days, `PUT /staff/{id}/support-access`.
- **Account:** "Owner & security" (own password change after re-auth, `POST /auth/password/change`; `GET /account/me`) and "Recent changes" (`settings.account.*` from the audit log).

## As built (04d)
- **Owner:** one admin per hospital (`users.owner`, unique per hospital). The first admin provisioning makes is the owner; the migration made each hospital's earliest admin the owner.
- **Protected:** nobody can deactivate the owner, disable their login, give them a new password/link, or remove their admin role (`409 owner`). The owner's own forgotten password goes through the admin reset (HMS approves).
- **Transfer:** owner only, password again (`.Again()`), to another active admin. A 6-digit code to each person (hospital OTP channel, template `ownership_code`, else HMS email); both entered within 10 minutes; 5 wrong tries end it. Audited for the hospital and the console; both people are emailed.
