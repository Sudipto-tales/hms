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

## Notes / decisions
