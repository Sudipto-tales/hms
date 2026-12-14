# 16 — Consultations (EMR) and prescriptions (module H4)

## Purpose
This is the doctor's screen:
- vitals, notes and ICD-10 diagnoses,
- **signed and versioned** (an addendum, never an overwrite),
- typed e-prescriptions or a **photo of the paper prescription**, sent to a chosen pharmacy.

**Demo reference:** Consultations (EMR), Prescriptions, paper Rx upload (`pages-rxscan.js`), Doctor dashboard (My Day), Clinical Overview.
**Design:** Doc 02 §C.
**Depends on:** 15 (the encounter starts from the queue); 13; 15a (item list).

## What we build
- **Tables:**
  - `encounters` (from the appointment or walk-in; status open → signed),
  - `vitals`,
  - `clinical_notes` (type, body, version, signed_by, signed_at),
  - `note_addenda`,
  - `diagnoses` (ICD-10 code, provisional/final),
  - `icd10_codes` (platform reference data),
  - `prescriptions`, `medication_orders`,
  - `rx_uploads` (file, pages, captured_by),
  - `rx_routing` (target pharmacy, status).
- **Rules:** a signed encounter is read-only; changes are addenda. All versions are kept.
- **API:** encounter open/get/sign; vitals; notes; diagnoses with ICD-10 search; prescriptions (drug search uses the item list from step 15a; free text only if a medicine isn't listed or Inventory is off); Rx upload (camera, file, PDF); print; send to pharmacy.
- **Screens:** consultation workspace (patient header, vitals, notes tabs, diagnosis search, Rx pad, history panel, version history), paper-Rx capture (camera on phone/tablet), printable Rx with the hospital letterhead, Doctor "My Day", Clinical Overview.

## How (in order)
1. Encounter + sign + addendum model with tests (signed notes can't be changed by any API).
2. Vitals, notes, ICD-10 search.
3. e-Rx + print.
4. Paper-Rx upload through the file service (step 06) + routing to a pharmacy (the queue comes in step 20).
5. Clinical Overview widgets.

## Client demo
Dr. Rao opens Rahul from the queue, records vitals, writes notes and diagnoses I10 (hypertension),
prescribes, and signs. He adds an addendum: the version history shows both versions. The front desk
photographs a paper prescription instead, and it appears on Rahul's profile.

## Done when
- [ ] Signed records can't be edited (tested at API and DB level).
- [ ] The prescription prints correctly on A4 and A5.
- [ ] Every open of an encounter is audited.

## As built (16a)
- Migration 000036: `icd10_codes` (platform list, seeded), `encounters` (one per appointment; vitals and the four notes as draft columns; `rev`; `signed_at/by`), `encounter_diagnoses`, `encounter_addenda` (version 2, 3…). Triggers `encounter_is_final`, `diagnosis_is_open`, `addendum_rules` freeze signed records.
- Code `internal/encounters`; module gate `emr` (marked built). Routes: `GET /encounters/today[?mine=1]`, `POST /encounters {appointmentId}` (idempotent), `GET /encounters/{id}` (audited), `PUT /encounters/{id}` (draft, `rev`), `POST /encounters/{id}/sign`, `POST /encounters/{id}/addenda {key, body}`, `GET /encounters?patient=`, `GET /icd10?q=`.
- From appointments: `appointments.GetVisit`, `VisitsOn`, `Today`, `Service.Finish` (with_doctor → completed), `Service.Changed`. From hospitalauth: `NamesOf`.
- Frontend `modules/hospital/consult/` (`/consult`, `?appt=` picks a visit); queue card "Open EMR" for the visit's doctor.
- For other modules: `encounters.Get(ctx, tx, id)` → `Brief` (branch, patient, doctor, signed).

## As built (16b)
- Migration 000037: `rx_sequences`, `prescriptions` (`RX-000001`; kind typed|scan; `doctor_id` or `outside_doctor`; status issued → sent → dispensed; `client_key`), `medication_orders` (lines; `item_id` when from the item list), `rx_pages` (uploaded loose, then attached). Triggers `prescription_is_final`, `rx_child_is_final`, `rx_page_rules`.
- Code `internal/prescriptions`; module gate `prescriptions` (marked built). Routes: `GET /prescriptions[?mine=1|?patient=]`, `GET /prescriptions/{id}` (audited), `GET /prescriptions/drugs?q=` (inventory gate; `available:false` when off), `GET /prescriptions/doctors`, `POST /prescriptions` (doctor only), `POST /prescriptions/pages` (raw body), `POST /prescriptions/scans`, `GET /prescriptions/{id}/pages/{n}` (signed link, audited).
- Perms: `prescription:read` (new), `prescription:write`, `prescription:upload`. Uses `doctors.Roster` (now with `RegNo`, `Qualification`), `inventory.Get/Search`, `patients.Get`, `encounters.Get`.
- Frontend `modules/hospital/prescriptions/` (`/prescriptions`); "Write prescription" in a consultation; Prescriptions tab on the patient record. Print: `printSheet` adds `@page { size: A4|A5 }` and `.print-area`.
- **20 (pharmacy):** move status to `sent`/`dispensed` with a plain UPDATE of `status` only; everything else is frozen.

## Notes / decisions
