# 14 — Doctors and schedules (module H2)

## Purpose
Doctors are employees (step 04) with clinical details. This step adds:
- specialty, registration number, fee and rooms,
- weekly slots and leave,
- the slot rules that appointments (step 15) book against.

**Demo reference:** Doctors › All Doctors, Schedules.
**Depends on:** 04, 12.

## What we build
- **Tables:** `doctor_profiles` (staff_id, specialty, registration no., council, fee, follow-up fee and days, room), `doctor_schedules` (branch, weekday, start, end, slot minutes, max patients), `doctor_leaves`, `schedule_exceptions`.
- **API:** doctors list/detail, schedule CRUD, leave CRUD, `slots?doctor&date` (computed free slots), interface `doctors.Slots(...)`.
- **Screens:** doctors list (cards with specialty and today's availability), doctor profile, weekly schedule editor (grid), leave calendar.

## How (in order)
1. Profile tables on top of `staff`.
2. Schedule + leave + exceptions.
3. Slot calculator (pure function + tests: overlapping rules, leave, holidays from step 12, branch time zone).
4. Screens.

## Client demo
Set Dr. Arjun Rao Mon–Fri 10:00–14:00, 15-min slots. Add leave on Wednesday: Wednesday's slots
disappear. Add a holiday in Settings: the slots close for every doctor.

## Done when
- [ ] The slot calculator has table tests for every rule combination.
- [ ] A doctor working at two branches gets slots per branch with no overlap.

## Notes / decisions
