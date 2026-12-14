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
- [x] Search returns in < 200 ms with 200k patients. (13a: TestSearchSpeed)
- [x] MRNs are unique and have no gaps under parallel registration. (13a: TestMRNsHaveNoGaps)
- [x] Consent is required before saving, and withdrawing it is recorded. (13a; no setting yet, see DEFERRED)

## Notes / decisions

## As built (13a, 2026-12-13)
- Migration 000033: `mrn_sequences`, `patients`, `patient_search_terms` (written by `termsOf` on register/edit; see `search` in patients.go: under RLS only leakproof `=`, `>=`, `<` can use an index, so no `LIKE`, no `||` in queries), `patient_identifiers`, `next_of_kin`, `insurance_policies`, `patient_consents` (purposes care/share/marketing). Code `internal/patients`, module gate `patients` (now marked built).
- Routes: `GET /patients?q=&filter=all|insured|noconsent` (`short: true` when no word has 2+ characters), `GET /patients/counts`, `GET /patients/duplicates?phone=`, `POST /patients` (form `key` makes a resend save once; 409 `duplicate` unless `confirmDuplicate`), `GET /patients/{id}` (audits `patient.viewed`), `PUT /patients/{id}` (`version`, 409 `stale`), `POST|DELETE /patients/{id}/consents/{purpose}`.
- For other modules: `patients.Get(ctx, tx, id, now)` → `Summary` (phone and marketing consent for messages; screens show only the last 4 digits).
- **13b next:** health card (demo `patient-card.js`, `card.html`; QR carries data in the URL fragment, only the ID signed), print layout, patient files (`internal/files`).

## As built (13b, 2026-12-13)
- `GET /patients/{id}/card` → `{token}` (patient id sealed with `crypto.Box`, owner `card/<tenant>`); `GET /patients/by-card?t=` → `{id}` (patient:read). Public page `/card` (frontend `patients/CardPage.tsx`) reads the fragment.
- Files: table `patient_files` (soft remove), `GET|POST /patients/{id}/files`, `GET|DELETE /patients/{id}/files/{file}` (open gives a short-lived link, audited).
- Profile tabs: Overview (card + details + consent), Files. Visits, prescriptions, lab and bills tabs come with 15, 16, 19, 17.
