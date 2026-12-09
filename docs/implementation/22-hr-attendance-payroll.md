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
- [ ] Payroll calculations match a reviewed spreadsheet for 10 sample employees.
- [ ] Published payslips can't change.
- [ ] Self-service shows only the employee's own data.

## Notes / decisions
