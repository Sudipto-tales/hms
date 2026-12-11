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
- [ ] Bed board updates live (SSE from step 15).
- [ ] Bed-charge posting is safe to re-run (re-running a day adds nothing).
- [ ] Merging an emergency record moves all its data to the real patient.

## Notes / decisions
