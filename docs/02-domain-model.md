# 02 — Domain Model

Every entity below is one of three **tenancy scopes**:

- **P** = Platform-global (no tenant) — e.g. Plan definitions.
- **T** = Tenant-scoped (`tenant_id`) — shared across all branches.
- **B** = Branch-scoped (`tenant_id` + `branch_id`) — belongs to one site.

> Convention: every T/B table carries `tenant_id` (and `branch_id` where B),
> `created_at`, `updated_at`, `created_by`, and soft-delete (`deleted_at`).
> Clinical records are **append-only / versioned** where legally required.

---

## A. Platform / Control plane

### Tenant `[T root]`
The hospital organization. `name`, `slug`, `category`, `status`, `plan_id`,
`isolation_tier` (shared | dedicated), `db_ref`, contact, billing info.

### Branch `[T]`
A site of a tenant. `tenant_id`, `name`, `code`, `address`, `timezone`,
`type` (clinic | hospital | diagnostic-center), `status`.

### Department `[B]`
`branch_id`, `name`, `type` (OPD | IPD | Lab | Radiology | Pharmacy | …),
`head_staff_id`.

### Category `[P]`
Clinic | Medical Shop | Hospital. Holds its plans, default modules and seed
template. See [Doc 08 §1](./08-platform-console.md#1-tenant-categories).

### Plan `[P]`
Subscription tier, **belongs to one category**, versioned (`plan_versions`). `name`, `price`, `billing_cycle`, `module_set` (which
modules it unlocks), `limits` (max branches, users, patients).

### Subscription `[T]`
`tenant_id`, `plan_id`, `status`, `started_at`, `renews_at`, `seats`,
payment-provider refs.

### ModuleConfig `[T or B]`
Which modules are enabled and their settings. `scope` (tenant | branch),
`module_key`, `enabled`, `settings` (JSON).

### User `[T]`
A login. `tenant_id`, `email`, `phone`, `password_hash`, `status`, `mfa`.
A user may be linked to a `Staff` record.

### Role `[T]`
`tenant_id`, `name`, `is_system`, `permissions[]`.

### UserBranchRole `[B]`
Join: which role a user holds at which branch. `user_id`, `branch_id`,
`role_id`.

### Platform tables
`platform_users`, `tenant_themes`, `tenant_status_events`, `subscription_events`,
`platform_invoices`, `payment_submissions`, `payment_accounts`, `access_requests`,
`persona_sessions`, `tenant_notes` — fields in [Doc 08 §10](./08-platform-console.md#10-new-tables).

### AuditLog `[T]`
Append-only. `actor_user_id`, `action`, `resource_type`, `resource_id`,
`branch_id`, `before/after` (or hash), `ip`, `at`.

---

## B. People

### Patient `[T]`
Scoped to **tenant** (so a chain shares one patient record across branches),
but every *visit* is branch-scoped. `tenant_id`, `mrn` (medical record no.),
`name`, `dob`, `sex`, `blood_group`, `contacts`, `address`.

- **PatientIdentifier `[T]`** — external IDs (national ID, insurance member
  no.). `patient_id`, `type`, `value`.
- **NextOfKin / Emergency contact `[T]`** — `patient_id`, `relation`, contact.
- **InsurancePolicy `[T]`** — `patient_id`, `payer_id`, `policy_no`,
  `valid_from/to`, `coverage`.

### Staff `[T]`
Employees (may or may not have a login). `tenant_id`, `type` (Doctor | Nurse |
Technician | Pharmacist | Accountant | Admin), `name`, `qualifications`,
`license_no`, `specialty`, `user_id?`.

- **StaffBranchAssignment `[B]`** — which branch(es) a staff member works at.
- **StaffSchedule / Availability `[B]`** — working hours, leave, slots.

---

## C. Clinical

### Appointment `[B]`
`branch_id`, `patient_id`, `doctor_id` (Staff), `department_id`, `scheduled_at`,
`status` (booked | checked-in | in-progress | completed | no-show | cancelled),
`channel` (walk-in | online | phone).

### Encounter / Visit `[B]`
The actual clinical event an appointment becomes. `type` (OPD | IPD |
Emergency), `patient_id`, `doctor_id`, `started_at`, `ended_at`, `status`.
Parent of the records below.

### Vitals `[B]`
`encounter_id`, `recorded_by`, BP, pulse, temp, SpO₂, height, weight, `at`.

### ClinicalNote `[B]`
`encounter_id`, `author_staff_id`, `type` (complaint | history | exam |
assessment | plan), `body`, versioned.

### Diagnosis `[B]`
`encounter_id`, `icd_code`, `description`, `type` (provisional | final).

### Prescription `[B]`
`encounter_id`, `patient_id`, `prescriber_id`, `issued_at`.
- **MedicationOrder `[B]`** — line items: `prescription_id`, `drug_id`, `dose`,
  `frequency`, `duration`, `route`, `instructions`.

### LabOrder `[B]`
`encounter_id`, `patient_id`, `ordered_by`, `priority`, `status`.
- **LabOrderItem `[B]`** — `test_id`, `status`.
- **LabResult `[B]`** — `lab_order_item_id`, `value`, `unit`, `reference_range`,
  `flag` (normal | high | low), `verified_by`, `reported_at`.

### RadiologyOrder / Report `[B]`
Same shape as lab, for imaging. `modality`, `body_part`, report + image refs.

---

## D. In-patient (IPD)

### Ward `[B]`
`branch_id`, `name`, `type` (general | ICU | private), `department_id`.

### Bed `[B]`
`ward_id`, `code`, `status` (available | occupied | cleaning | blocked),
`tariff_id`.

### Admission `[B]`
`patient_id`, `encounter_id`, `bed_id`, `admitting_doctor_id`, `admitted_at`,
`discharged_at`, `status`, `discharge_summary_id`.

### NursingRecord / MedicationAdministration `[B]`
`admission_id`, `staff_id`, drug given, `at`, vitals rounds.

---

## E. Operational

### Pharmacy / Inventory
- **Product `[T]`** — drug/consumable master. `name`, `form`, `generic`,
  `manufacturer`, `tax_class`. (Shared catalog across branches.)
- **StockItem `[B]`** — stock per place (store, pharmacy, ward, lab) in a branch. `product_id`, `batch_no`,
  `expiry_date`, `quantity`, `cost`, `mrp`.
- **StockMovement `[B]`** — receipts, issues, returns, adjustments
  (append-only ledger).
- **PharmacySale / Dispense `[B]`** — links a prescription or counter sale to
  stock movements + an invoice.

### Billing
- **Charge `[B]`** — one billable event (consultation, test, item, bed day). `patient_id`, source,
  amount, `status` (unbilled | drafted | billed | cancelled). The biller selects charges into an invoice.
- **Invoice `[B]`** — `patient_id`, `encounter_id?`, `status` (draft | issued |
  paid | partially-paid | void), totals, tax.
  - **InvoiceLine `[B]`** — `invoice_id`, `item_type` (consultation | lab |
    pharmacy | procedure | bed), `ref_id`, `qty`, `unit_price`, `tax`.
- **Payment `[B]`** — `invoice_id`, `method`, `amount`, `txn_ref`, `at`.
- **ServiceCatalog / Tariff `[B or T]`** — priced services (consultation fees,
  procedures, bed charges) with per-branch overrides.

### Insurance / Claims
- **Payer `[T]`** — insurance company / TPA / government scheme.
- **Claim `[B]`** — `invoice_id`, `payer_id`, `policy_id`, `status`
  (submitted | approved | rejected | settled), `approved_amount`.

### Notifications
- **NotificationTemplate `[T]`** — per channel (SMS | email | WhatsApp).
- **NotificationLog `[B]`** — what was sent, to whom, status.

---

## F. Relationships at a glance

```
Tenant 1──* Branch 1──* Department
Tenant 1──* Patient 1──* Encounter *──1 Branch
Patient 1──* Appointment ─(becomes)→ Encounter
Encounter 1──* { Vitals, ClinicalNote, Diagnosis,
                 Prescription, LabOrder, RadiologyOrder }
Prescription 1──* MedicationOrder *──1 Product
LabOrder 1──* LabOrderItem 1──1 LabResult
Admission 1──1 Bed, Admission *──1 Patient
Encounter 1──* InvoiceLine *──1 Invoice 1──* Payment
Invoice 1──* Claim *──1 Payer
Product 1──* StockItem (per branch) 1──* StockMovement
```

## G. Cross-cutting rules

- **Patient is tenant-scoped, visits are branch-scoped** — one patient record
  usable across a chain, while clinical/financial events stay attributed to the
  branch where they happened.
- **Append-only where it matters** — audit log, stock ledger, clinical notes,
  lab results. Corrections are new versions, not overwrites.
- **Every money and stock number is derived from a ledger**, not stored as a
  single mutable balance.
- **Reference/code data** (ICD codes, drug catalog, lab test catalog) can be
  platform-seeded and tenant-extendable.
