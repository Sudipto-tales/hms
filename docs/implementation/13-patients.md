# 13 — Patients, profile and health card (module H1)

## Purpose
One patient record per hospital (shared by all branches), found in seconds by name, phone or MRN.
Every clinical, billing and portal feature points at it. DPDP consent is captured here.

**Demo reference:** Patients › All Patients, Register Patient, patient profile (tabs), health card (`card.html`, `patient-card.js`).
**Design:** Doc 02 §B.
**Depends on:** 04, 12.

## What we build

### Tables (`patients_*`)
- `patients` (MRN, name, DOB, sex, blood group, phone, address).
- `mrn_sequences` (per tenant, no gaps).
- `patient_identifiers` (Aadhaar/ABHA masked, insurance member no.).
- `next_of_kin`.
- `insurance_policies`.
- `patient_consents` (purpose, granted_at, withdrawn_at, captured_by).
- `patient_files` (documents, photos).

Search: `pg_trgm` index on name + phone + MRN.

### API (`patients/*`)
- Register (duplicate check by phone + name + DOB).
- Search, get, update (versioned).
- Identifiers, kin, insurance, consents.
- Files.
- Health card data (signed token for the QR).
- Registry interface for other modules: `patients.Summary(id)`.

### Screens
- Patients list with search and filters.
- Register form (Identity · Emergency contact & medical · Insurance · Consent (DPDP Act) · "After saving").
- Patient profile (Overview with the health card · Visits · Prescriptions · Reports · Bills · Files · Activity).
- Two-sided health card with a QR that opens `card` on any phone. The card data travels in the URL fragment, so it never reaches the server; only an ID is signed.

## How (in order)
1. Tables + RLS + MRN sequence (safe when two front desks register at the same moment).
2. Register + duplicate warning + search.
3. Profile shell (the other tabs fill in as modules arrive).
4. Health card + QR + print layout.
5. Consent capture + marketing opt-in flag (used by step 07 routing).
6. Every profile open writes a `patient.viewed` audit row (Doc 11 G17).

## Client demo
Register Rahul Sharma at the front desk, find him by the last 4 digits of his phone, open his
profile, print and scan the health card on a phone. Show the audit row "Priya viewed Rahul's record".

## Done when
- [ ] Search returns in < 200 ms with 200k patients.
- [ ] MRNs are unique and have no gaps under parallel registration.
- [ ] Consent is required before saving (setting), and withdrawing it is recorded.

## Notes / decisions
