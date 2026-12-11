# 03 — Feature Modules

Each module is independently toggleable per tenant/branch via `ModuleConfig`
(see [Doc 01 §3](./01-tenancy-and-architecture.md#3-module-configuration-the-which-features-model)).
A module ties together: UI screens, API routes, permissions, and the domain
entities it owns.

## Module catalog

### Core (always on)
| Module | What it does | Key entities |
|--------|--------------|--------------|
| **Tenant & Branch Admin** | Manage org, branches, departments, settings | Tenant, Branch, Department |
| **User & RBAC** | Users, roles, permissions, branch assignments | User, Role, UserBranchRole |
| **Patient Registry** | Register/search patients, MRN, demographics | Patient, Identifier, Insurance |
| **Billing & Payments** | Invoices, payments, tariffs, receipts | Invoice, Payment, ServiceCatalog |
| **Audit & Security** | Audit log, access history | AuditLog |

### Clinical
| Module | What it does | Key entities |
|--------|--------------|--------------|
| **Appointments / OPD** | Scheduling, queue, check-in | Appointment, Encounter |
| **EMR / Clinical** | Vitals, notes, diagnoses, history | Encounter, Vitals, ClinicalNote, Diagnosis |
| **Prescriptions** | e-prescribing, drug interactions | Prescription, MedicationOrder |
| **Laboratory (LIS)** | Test orders, results, reporting | LabOrder, LabResult |
| **Radiology (RIS)** | Imaging orders, reports | RadiologyOrder, Report |

### In-patient
| Module | What it does | Key entities |
|--------|--------------|--------------|
| **IPD / Ward Mgmt** | Admissions, bed board, transfers, discharge | Ward, Bed, Admission |
| **Nursing** | Rounds, medication administration, charts | NursingRecord |
| **OT / Procedures** | Surgery scheduling, procedure notes | (OTSchedule, ProcedureNote) |

### Operational
| Module | What it does | Key entities |
|--------|--------------|--------------|
| **Inventory** | Items, stock, batches/expiry, purchase, department use | Product, StockItem, StockMovement |
| **Pharmacy** | Dispensing and counter sales, on top of Inventory | PharmacySale, Dispense |
| **Insurance & Claims** | Policies, pre-auth, claim submission | Payer, Claim |
| **Notifications** | SMS/email/WhatsApp reminders & alerts | Template, NotificationLog |
| **Reports & Analytics** | Dashboards, financial/clinical reports | (derived) |

### Platform (your side)
| Module | What it does |
|--------|--------------|
| **Tenant Management** | Sign-up, plans, provisioning, isolation tiers |
| **Subscription & Billing** | Plans, metering, invoicing tenants |
| **Onboarding Engine** | Declarative tenant provisioning |
| **Platform Admin** | Monitor tenants, support, impersonation (audited) |

---

## Suggested build phasing

> Don't build all modules at once. Ship a usable clinic product first, then
> layer up to hospital-grade.

### Phase 0 — Foundation
Multi-tenancy, RBAC, onboarding, audit, the control plane. No clinical value
yet, but everything rests on it. **Get tenancy isolation right here.**

### Phase 1 — MVP (small clinic can go live)
- Patient Registry
- Appointments / OPD
- EMR (vitals + notes + diagnosis)
- Prescriptions
- Billing & Payments
- Basic Notifications (appointment reminders)

### Phase 2 — Diagnostics & Pharmacy
- Laboratory (LIS)
- Pharmacy & Inventory
- Radiology (RIS)
- Reports & Analytics (v1)

### Phase 3 — Hospital-grade (IPD)
- IPD / Ward & Bed management
- Nursing
- OT / Procedures
- Insurance & Claims

### Phase 4 — Scale & differentiate
- Dedicated-DB enterprise tier
- Advanced analytics / dashboards
- Patient portal / mobile app
- Integrations (lab machines, payment gateways, government health IDs)

---

## MVP recommendation

For the **first sellable version**, target a **single-branch clinic** with:
Patient Registry + Appointments + EMR + Prescriptions + Billing, on top of the
Phase-0 foundation. It's a complete loop (book → see → prescribe → pay) and
proves the multi-tenant plumbing before you add the heavy hospital modules.
