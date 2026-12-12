# 10 — Console dashboard, platform team & roles, audit viewers (module P5)

## Purpose
This finishes the Platform Console so the HMS team can **run the business day to day**:
- one screen showing what needs attention,
- team members with the right roles,
- searchable audit trails.

Design: [Doc 08 §3](../08-platform-console.md), [Doc 10 §4](../10-system-architecture.md).

**Depends on:** 08 (money numbers), 09 (access requests).
**Gaps to decide first:** G5 (Developer role).

## What we build

### Dashboard
KPI tiles:
- active hospitals,
- MRR (sum of active subscriptions, monthly-equivalent),
- expiring in 7 days,
- payments waiting,
- access requests waiting,
- hospitals stuck in setup.

Plus a "Needs attention" list and recent activity.

All numbers come from one `GET /api/v1/platform/dashboard`, cached for 60 s.

### Platform team
- Members list.
- Invite (already built in step 02).
- Change role (re-auth).
- Disable.
- Reset MFA (another Owner, audited).
- Unlock a locked account.
- Roles: Owner, Finance, Support, Viewer, Developer (fixed set in v1; the permission matrix from Doc 08 §3.1 is in code).

### Audit viewers
- **Console:** platform audit log, filters (user, action, target, date), CSV export (the export itself is audited).
- **Hospital app:** tenant audit log for the Tenant Admin, with the same filters. It includes persona sessions.

### End-to-end check
The swimlane in `demo/creation-flow.html` (Platform Admin → System → Tenant Admin → Staff) is run as the acceptance test for the whole platform core.

## How (in order)
1. Dashboard query + endpoint + tiles.
2. Team management screens + role guard tests per Doc 08 §3.1.
3. Audit list API with cursor paging over the partitioned tables + export job.
4. Run the creation-flow acceptance test end to end on a fresh `make local-up`.

## Client demo
Log in as Owner, then as Finance, then as Support: each sees a different console. The dashboard
shows Sun's pending proof and Moon expiring. Open the audit log and filter "everything Ravi did
today".

## Done when
- [x] Each platform role is tested against the matrix in Doc 08 §3.1.
- [x] The audit list stays fast (< 300 ms) with 1M rows.
- [ ] (user test: the creation-flow swimlane, see DEFERRED) **Platform core complete**: the console can onboard, bill and support a hospital end to end.

## Notes / decisions
**10 plan (auto mode, 2026-12-12); tick as built.** G5 is already in code (`platformauth/roles.go`); Developer also gets `console:view` (demo matrix: "View tenants"; no actions).
- [x] 10.1 Team (built, tests green; `platformauth/team.go`, `modules/platform/team/`): `PATCH /team/{id}/role`, `POST /team/{id}/{disable,enable,unlock,reset-mfa}`, all Owner + reauth, audited; never yourself; the last active Owner can't be demoted or disabled; disable and role change end the member's sessions; reset MFA = another Owner, the member sets up password and authenticator again from a new invite link (the CHECK on `platform_users` needs both for `active`). Enable returns a member to active only if they had finished setting up, else invited. Last-Owner rule is a pure function with a table test (the shared test DB always has other Owners). Console Team page (demo `team`): list, invite, role select, Disable/Enable, menu: Unlock, Reset 2-step, Resend invite; the role matrix card.
- [x] 10.2 Audit (built, tests green; `audit/list.go`, `platformauth/activity.go`, `hospitalauth/auditlog.go`, `ui/AuditLog.tsx`): migration 21 indexes (`at DESC, seq DESC`; tenant `tenant_id, at DESC, seq DESC`). Console `GET /audit` (PermView; filters user, action prefix, target type+id, from/to dates IST; keyset cursor `at,seq`; 50 a page), `GET /audit.csv` (Owner, audited `audit.exported`, max 50 000 rows, streamed). Hospital `GET /app/audit` + `/app/audit.csv` for the Tenant Admin, includes persona rows (`supportBy`). 1M-row speed test in a rolled-back transaction (`audit/list_test.go`, ~25 s). Lists run with `plan_cache_mode = force_custom_plan` so the optional filters still use the indexes. The hospital export is `.Own()` (never in a support session) and has no reauth yet (the hospital app has no reauth dialog). Export is `audit:export`, Owner only, with reauth.
- [x] 10.3 Dashboard (built, tests green; `internal/dashboard`, `subscription/board.go`, `hospitalauth.WaitingResets`, `platformauth.Recent`): `GET /dashboard` (cached 60 s in Redis): active hospitals, MRR (monthly equivalent of active/due/grace subscriptions), expiring in 7 days, payments waiting, access requests waiting, stuck in setup (> 7 days provisioning/setup), needs-attention list, recent activity. Each tile only for roles that may act on it.
- 10 built 2026-12-12, `make check` green. "Stuck in setup" = status provisioning or setup (setup flows with a day count come with step 26a). No signed-in page polls the server (`lib/polling.test.ts`): a poll counted as activity kept idle sessions awake; Access Requests and the Channels tab lost their 5–10 s polls (they refresh on tab focus).

