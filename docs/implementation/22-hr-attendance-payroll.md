# 22 — HR: attendance, leave, shifts, payroll, employee self-service (modules A1–A4)

## Purpose
This step lets the hospital run its people:
- attendance with corrections,
- leave quotas and approvals with a roster clash check,
- shift rosters and swaps,
- monthly payroll with PF/ESI/TDS,
- payslips.

Every employee gets **My Work** self-service.

**Demo reference:** HR & Payroll menu (Attendance, Leave Requests, Payroll, Shift Management), My Work (My Attendance, My Leave, My Payslips), HR dashboard, Employee home.
**Depends on:** 04 (staff).

## What we build
- **Tables:**
  - `attendance_records` (check in/out, source: app / biometric / manual),
  - `attendance_corrections`,
  - `attendance_rules` (late, half-day),
  - `leave_types`, `leave_balances`, `leave_requests`,
  - `shift_templates`, `rosters`, `shift_swaps`,
  - `salary_structures`,
  - `payroll_runs`, `payslips` (locked once published),
  - `statutory_settings` (PF, ESI, TDS slabs).
- **Rules:**
  - a payroll run is calculated, then reviewed, then published, and is immutable after that,
  - leave approval warns about roster clashes,
  - corrections need approval.
- **Screens:** attendance register (by branch and shift), corrections queue, leave approvals with clash warning, roster editor (week grid), payroll run wizard, payslip PDF, My Attendance (check in/out), My Leave, My Payslips.

## How (in order)
Attendance → leave → shifts → payroll (calculation engine with table tests per statutory rule) → self-service → HR dashboard.

## Client demo
Bablu checks in from his phone. Neha approves his leave and sees a roster clash warning. At month
end Neha runs payroll: attendance and leave feed the pay, PF/ESI are deducted, and Bablu downloads
his payslip from My Payslips.

## Done when
- [ ] Payroll calculations match a reviewed spreadsheet for 10 sample employees. (They match `sample.csv`, worked out separately from the code; **the accountant's review is still open**.)
- [x] Published payslips can't change.
- [x] Self-service shows only the employee's own data.

## As built (22a): attendance, leave, shifts
- Package `internal/hr`, migration 000048, modules `attendance` (with leave) and `shifts`. Half-days are the unit everywhere. Rules, leave types and shifts M/E/N/G are seeded the first time a hospital opens HR.
- `days.go` `judge` decides a day: HR's mark → leave → times → absent. Late never cuts pay; a missing check-out counts as present but is flagged; a published shift beats the weekly off and holidays; nobody is absent before `starts_on`, before joining, or in an exempt job.
- For payroll: `hr.MonthOf` (unpaid half-days per person), `hr.LockMonth` / `hr.UnlockMonth`. A locked month refuses corrections, past marks, and leave or rosters that would change pay.
- Check-in says `in` or `out`, never toggles. A night shift is one record on the day it starts.
- Leave: a balance is the yearly days (by months for someone who joins mid-year) + carried + HR's adjustment. `leave_days` has one row per person and day, so leave can't overlap. A doctor's approved leave blocks their slots (`doctors.GiveLeave` / `TakeBackLeave`).
- Roster: a plan is seen only by HR until published. Swap: ask → colleague agrees → HR approves; refused if the roster moved meanwhile.
- Nobody decides their own request except a Tenant Admin. Rules, leave types and shift types need the permission at every branch.
- Screens in `modules/hospital/hr`: `/attendance`, `/leave`, `/shifts`, `/me/attendance`, `/me/leave`. One-click actions use `useAct`, which holds its guard 600 ms: a fast reply turned "Check in" into "Check out" under a double click.

## As built (22b): payroll
- Package `internal/payroll`, migration 000049, module `payroll`. `calc.go` is pure (`Calculate`, `AnnualTax`, `Defaults`); `sample.csv` holds the 10 employees. Money in paise, rates in basis points.
- `workOut` calculates a month live for the review screen. **Process** takes `hr.LockMonth`, works it out again and stores payslips; the browser sends the head count and net total it showed, and a difference is refused (`pay_changed`). **Send back** deletes them and unlocks attendance. **Publish** is final.
- A payslip is a full snapshot (name, rates' result, PAN, sealed bank account). Triggers: never updated; no insert or delete once approved/published; a run only moves forward.
- One run at a time, in month order, under the advisory lock `payroll:<tenant>`. Salaries are dated by month and can't change for a month already run.
- Bank accounts: `crypto.Box`, owner `pay:<tenant>:<user>`, opened only for the bank file.
- Permissions: `payroll:read` (by branch), `payroll:process`, `payroll:approve`, `payslip:publish` (runs need them at every branch). Money writes ask for the password again.
- Screens in `modules/hospital/payroll`: `/payroll`, `/salaries`, `/payroll/settings`, `/me/payslips`.

## Notes / decisions
