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
- [x] The slot calculator has table tests for every rule combination.
- [x] A doctor working at two branches gets slots per branch with no overlap.

## Notes / decisions
- **Design (auto mode, 2026-12-13):** module `internal/doctors` (gated `doctors`). A doctor = an employed `users` row with job type `doctor` (read through `hospitalauth.Doctors`/`DoctorByID`). Profile created by the first PUT on the Doctors page (not in the staff wizard). Fee, follow-up fee in paise; follow-up days 0–90; reg. no. 4–30 `A–Z 0–9 / . -`, unique per hospital. Specialty from a fixed list.
- **Schedule:** `PUT /doctors/{id}/schedule/{branch}` replaces that branch's weekly sessions (several per day allowed); slot 5/10/15/20/30/45/60 min; max patients optional (null = as many as fit). A doctor's sessions never overlap, across branches too (checked with the profile row locked). Not clipped to OPD hours.
- **Leave:** whole days, from–to, hospital-wide (all branches); overlapping leave refused; only future/current leave can be removed. **Exception:** one date at one branch, `off` or new hours, replaces that day's weekly sessions there.
- **Slots:** pure `Compute` (weekday sessions, exceptions, leave, branch holidays from `settings.HolidaysOn`, now, IST). Past slots today are left out. Bookings subtract in step 15 (`Slots` interface).
- **Perms:** list/detail/slots `doctor:read` (current branch: home branch or a session there; everywhere → all); profile `doctor:update` at the home branch; schedule & exceptions `schedule:manage` at that branch; leave `schedule:manage` at the home branch. `doctor:create` unused until the staff wizard adds clinical details.

## As built (14)
- Migration 000031 (`doctor_profiles`, `doctor_schedules`, `doctor_leaves`, `schedule_exceptions`). Code `internal/doctors`: `slots.go` (pure `Compute`, `Overlap`, `Rules.Planned/Open`), `service.go`, `http.go`. Users read via `hospitalauth.Doctors/DoctorByID`; holidays via `settings.Holidays(ctx, tx, from, to)`.
- **For step 15:** `(*doctors.Service).Slots(ctx, tx, doctor, branch *uuid.UUID, day)` gives free slots before bookings; subtract booked ones there. The bill (17) copies `fee_paise` / `followup_paise`.
- Settings `Step.Module` hides a checklist step while its module is off. `modules.built` marks a module as built for the console.
- Frontend: `modules/hospital/doctors/` (DoctorsPage = demo All Doctors table + a doctor panel built from the kit, SchedulesPage = demo renderSchedules). Menu: Doctors, Schedules (module `doctors`, `doctor:read`).
