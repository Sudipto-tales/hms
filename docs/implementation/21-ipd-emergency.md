# 21 — In-patient (wards & beds) and Emergency (modules H1, H2 of Doc 08)

## Purpose
This step adds:
- **IPD:** a live bed board; admit, transfer and discharge with a summary; bed charges flow into billing.
- **Emergency:** registration in seconds with minimal fields, triage level and bay, and alerts to the on-call doctor.

**Demo reference:** Bed Management, Emergency (badge in the menu), Nurse role.
**Design:** Doc 02 §D.
**Depends on:** 13, 16, 17.

## What we build
- **Tables:**
  - `wards`, `beds` (status: available / occupied / cleaning / blocked; tariff),
  - `admissions`, `bed_transfers`,
  - `discharge_summaries` (versioned, signed),
  - `er_visits` (triage level, bay, arrival mode, outcome).
- **Rules:**
  - a bed can't be double-occupied (unique index),
  - bed days post daily as charges (step 17), shown on the interim bill,
  - an emergency patient can be registered with only a name or "Unknown", and merged with the full record later.
- **Screens:** ward/bed board (colour by status), admit drawer, transfer, discharge (summary + final bill), emergency board (triage colours), quick registration.
- **Jobs:** daily bed-charge posting; on-call alert via `notify`.

## How (in order)
Wards/beds → admission + board → transfers → daily charges → discharge summary + final bill → emergency.

## Client demo
Admit Rahul to Ward B bed 12, move him to the ICU, and discharge him with a summary: the final bill
shows bed days per ward. An unknown accident patient is registered in 10 seconds and triaged red;
the on-call doctor gets a WhatsApp alert.

## Done when
- [x] Bed board updates live (SSE from step 15).
- [x] Bed-charge posting is safe to re-run (re-running a day adds nothing).
- [x] Merging an emergency record moves all its data to the real patient.

## Notes / decisions

## As built (21a, 2026-12-13)
- Migration 000032 (`wards`, `beds`). Code `internal/wards` (module gate `ipd`). Routes: `GET /beds` (board, `bed:manage`), `PUT /beds/{id}/status` (available/cleaning/blocked), `GET|POST /wards`, `PUT /wards/{id}`, `PUT /wards/{id}/active`, `POST /wards/{id}/beds` (prefix/from/count), `PUT /beds/{id}/active` (all `ward:manage`). Board picks `?branch=`, else the browser's branch, else the main one.
- New permission `ward:manage` (Set up wards & beds). Price per bed-day = `wards.tariff_id` → price list; read through `settings.PricesAt(ctx, tx, branch)`.
- **For 21:** an admission sets `beds.status = 'occupied'` (only it may), with the bed row locked; the "occupied" refusals (`occupied`, `ward_in_use`) are already in place. Bed board SSE waits for step 15's stream.
- Checklist step `wards` (hospital category, module ipd). Frontend `modules/hospital/beds/` (BedsPage = demo renderBeds; WardsPage built from the kit).

## As built (21, 2026-12-14)
- Migration 000046. Code `internal/ipd` (admissions, bed stays, discharge summaries, ER visits/bays/on-call; job `ipd:bed_days` at 00:05 IST). Beds are read/locked through `wards` (`LockBed`, `BedsOf`, `SetStatus`); bed-days post through `billing.Post` source `bed`.
- Routes (module ipd, `bed:manage`): `GET /beds/stream`, `GET|POST /admissions`, `GET /admissions/{id}`, `POST /admissions/{id}/transfer|advise|discharge`, `POST /admissions/{id}/summary` (`discharge:sign`). Module emergency (`emergency:manage`): `GET /er`, `/er/stream`, `POST /er`, `/er/{id}/assign|triage|close`, `PUT /er/oncall`, `POST /er/bays`, `PUT /er/bays/{id}`.
- Temporary patients: `patients.AddTemporary`; `POST /patients/{id}/merge` (`patient:merge`, password again) moves rows through each module's `MovePatient` (list in `internal/movers`). **Any new module that stores `patient_id` must add a mover there.** Final-record triggers let only `patient_id` change while `hms.merge = on`.
- Live updates: `internal/live` (Redis pub/sub + SSE) shared by appointments, beds, ER.
- Frontend: `beds/BedsPage` (demo renderBeds + admit/stay/transfer/discharge/summary dialogs in `ipdDialogs.tsx`), `emergency/EmergencyPage` (demo renderEmergency; Set up dialog built from the kit), `patients/MergeDialog` (built from the kit).
