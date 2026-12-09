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
- [ ] Each platform role is tested against the matrix in Doc 08 §3.1.
- [ ] The audit list stays fast (< 300 ms) with 1M rows.
- [ ] **Platform core complete**: the console can onboard, bill and support a hospital end to end.

## Notes / decisions
