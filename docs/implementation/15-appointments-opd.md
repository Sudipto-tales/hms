# 15 — Appointments and OPD queue (module H3)

## Purpose
This is the front desk's main screen:
- book (walk-in, phone, online),
- check in,
- run a live queue,
- show tokens on a waiting-room display,
- send reminders.

It starts the clinical loop that steps 16–17 complete.

**Demo reference:** Appointments › Calendar, OPD Queue, waiting-room display; Receptionist dashboard (Front Desk).
**Depends on:** 13, 14; 07 for reminders.

## What we build
- **Tables:** `appointments` (patient, doctor, branch, department, slot, status: booked → checked-in → with-doctor → completed / no-show / cancelled, channel, token no.), `queue_tokens` (per doctor per day), `appointment_events`.
- **Rule:** no double booking. Enforced by a unique index on (doctor, slot) for active statuses, plus a business-invariant check registered in step 11.
- **API:** book, reschedule, cancel (with reason), check-in, call next, start, complete, no-show; calendar feed; queue feed.
- **Live updates:** SSE stream per branch queue, so reception, doctor and display stay in sync (decide SSE here; Doc 11 G24).
- **Jobs:** reminder (via `notify`, purpose = appointment) at T-24 h and T-2 h; automatic no-show at end of day.
- **Screens:** calendar (day/week, per doctor), booking drawer (search patient or quick-register), OPD queue board, full-screen **waiting-room display** (tokens, no names; DPDP), Front Desk dashboard tiles.

## How (in order)
1. State machine + tables + uniqueness rule + tests.
2. Booking APIs on top of `doctors.Slots`.
3. Queue + SSE.
4. Reminders + no-show job.
5. Screens + display page (kiosk mode, no login: a signed display link per branch).

## Client demo
Priya books Rahul at 10:30 and he gets a WhatsApp reminder. He arrives and is checked in with token
A-07. The display shows "A-07 → Room 3". Dr. Rao calls the next patient, and every screen updates
at once.

## Done when
- [x] Double booking is impossible, even with two clerks at the same moment (test).
- [x] Queue updates reach all screens in < 2 s.
- [x] Reminders respect the patient's channel and opt-in.

## Notes / decisions

## As built (15)
- Migration 000034: `appointments` (status booked → checked_in → with_doctor → completed; no_show, cancelled final; token per doctor per day; `remind`, `reminded` 0/1/2), `appointment_events` (`by_user` NULL = nightly job). Unique `one_booking_a_slot` (doctor, starts_at) where not cancelled; `one_token`.
- Code `internal/appointments`: `appointments.go` (routes, `CanMove` state machine, per-doctor-day advisory lock), `http.go` (book, move, cancel, check-in, no-show, call, call-next, complete, list, slots, get), `live.go` (SSE via Redis topic `appointments:<tenant>:<branch>`, display link + public `/display/{token}`), `jobs.go` (`Jobs.Remind` every 10 min, `Jobs.Missed` 00:10 IST; registered in cmd/worker).
- Other modules: `patients.Many`, `patients.ErrNoPatient`; `doctors.Roster` (doctors with clinical details, their branches). `modules.Switcher(key)` for jobs.
- Permissions: `appointment:read|create|cancel`, new `queue:run`. Statuses and `token` are for 16 (consultation opens from with_doctor) and 17 (bill after completed).
- Frontend `modules/hospital/appointments/`: CalendarPage (demo renderCalendar), QueuePage (renderQueue), dialogs (apptModal booking, openDetail + reschedule/cancel, built from the kit), DisplayPage (q-tv, full screen, public route). `useLive(path, key)` = EventSource that invalidates queries.
