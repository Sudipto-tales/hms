# 19 — Laboratory and radiology (modules H7, K8)

## Purpose
Doctors order tests from the consultation. The lab collects samples, enters results with reference
ranges and flags, verifies them, and the report reaches the patient. Radiology follows the same
pattern with imaging orders and reports.

**Demo reference:** Laboratory (LIS), Radiology (RIS), "Lab report ready" and "Critical imaging finding" notifications.
**Design:** Doc 02 §C.
**Depends on:** 16 (orders from the encounter), 17 (charges); 07 (report delivery).

## What we build
- **Tables:**
  - `lab_tests` (catalogue: code, name, sample type, unit, reference ranges by age and sex, price),
  - `lab_panels`,
  - `lab_orders`, `lab_order_items` (status ordered → collected → resulted → verified → reported),
  - `lab_samples` (barcode),
  - `lab_results` (value, flag, versioned),
  - `radiology_orders`, `radiology_reports` (modality, body part, findings, impression, image links, critical flag).
- **Rules:**
  - only verified results are released,
  - corrections are new versions,
  - critical values alert the ordering doctor (`notify`, purpose = alert).
- **API and screens:**
  - order from the consultation,
  - lab worklist (by status), sample collection with barcode labels,
  - result entry grid with automatic flags,
  - verify screen,
  - report PDF on the letterhead, sent by email/WhatsApp,
  - radiology worklist + report editor.
- **Billing:** order items post charges (step 17), which the biller selects in the bill builder.

## How (in order)
Catalogue (CSV import) → orders → samples → results + flags → verification → PDF + delivery → radiology.

## Client demo
Dr. Rao orders a CBC. The lab tech collects the sample (barcode), enters results (Hb low, flagged),
and the pathologist verifies. The report PDF reaches Rahul on WhatsApp, and the bill shows the CBC line.

## Done when
- [ ] Results can't be released without verification.
- [ ] Reference-range flags are tested for age and sex bands.
- [ ] Critical-value alerts reach the doctor in < 1 min.

## Notes / decisions

## As built (19a)
- Module `internal/lab`, migration 000041. Tables `lab_tests` (parameters + ranges as JSON), `lab_orders`, `lab_order_items`, `lab_samples`, `lab_sequences`. Results (19b) go in a new table; they must copy the range they used.
- Item statuses: ordered → collected → processing → review → released, or cancelled (only from ordered). A trigger refuses going back, changing what was ordered, and any delete; orders and samples never change.
- Routes: `/lab/catalogue` (+ `/import`, `/export`; `lab:setup`), `/lab/tests` and `/lab/doctors` (order form; `lab:order`), `POST /lab/orders` (key = double-submit guard), `GET /lab/orders?patient=|encounter=`, `/lab/worklist` (`lab:read`, branch), `POST /lab/items/{id}/collect|start` (`lab:result`), `/cancel` (`lab:order`).
- Billing: `billing.Post` (source `lab`, ref = item id) on order; `billing.Withdraw` on cancel. 19b's report must not change a charge.
- Frontend: `modules/hospital/lab` (`/lab`, `/lab/tests`), `OrderDialog` also in the consultation; `code128()` in `lab.ts`; `printSheet(el, 'label')` prints 50 × 25 mm.

## As built (19b)
- Migration 000042: `lab_results` (versions; only `verified_by/at` may be added, once), `lab_critical_acks`, `lab_orders.reported_at` (set once). `lab/results.go` (range choice `template`, `judge`, enter/verify/correct), `lab/report.go` (report from verified results only, sealed 30-day link, public `POST /lab/report`, criticals, ack).
- Routes: `GET /lab/items/{id}/result` (audited), `POST …/results` (`lab:result`), `…/verify` and `…/correct` (`lab:verify`; `version` = newest seen, else 409 `stale`), `GET /lab/orders/{id}/report` (audited, gives the link), `POST /lab/report` (public, token in body), `GET /lab/critical`, `POST /lab/results/{id}/ack` (`lab:order`).
- Messages after commit: `lab_critical` (purpose alert) at entry/correction with a critical value; `lab_report` (purpose report) once per order. `patients.Summary.Born` and `hospitalauth.ContactOf` were added for this.
- Frontend: `lab/results.tsx` (ResultsDialog, ReportSheet/ReportDialog, PatientLab tab), `lab/ReportPage.tsx` at `/report` (public). Radiology (19c) can reuse ReportDialog's print/share pattern.

## As built (19c)
- Module `internal/radiology` (gate `radiology`, marked built), migration 000043: `rad_orders` (status forward only, details frozen), `rad_images` (files, frozen), `rad_reports` (signed versions, frozen; version > 1 needs a reason), `rad_critical_acks`, `rad_sequences`; charges source `radiology`.
- Routes: `/radiology/form`, `POST /radiology/orders` (key), `/radiology/orders?patient=|encounter=`, `/radiology/worklist`, `/radiology/orders/{id}` (audited), `…/start`, `…/done`, `…/cancel`, `…/images` (raw body), `GET /radiology/images/{id}` (signed link, audited), `POST|GET …/report` (sign / printable + link), public `POST /radiology/report`, `/radiology/critical`, `POST /radiology/reports/{id}/ack`.
- Frontend `modules/hospital/radiology`: RadiologyPage, dialogs (OrderDialog also in consult), PatientImaging (`StudyList` for record tab and consult), ImagingPage at `/imaging` (public).
