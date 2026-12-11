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
