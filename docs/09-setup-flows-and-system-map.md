# 09 — Setup Flows, System Map, Checkpoints & Deployments

Two more Platform Console areas:

1. **Setup Flows**: the Platform Admin designs the onboarding steps a tenant
   follows after first sign-in. There is one flow per category (Hospital, Clinic,
   Medical Shop) plus Other / custom.
2. **System Map**: a live process-flow diagram of every module and its functions.
   - **Checkpoints** on each module raise an **alert** the moment something fails.
   - A **Deployments** view ties failures to releases.
   - Visible to the **Platform Admin (Owner)** and the **Platform Developer**.

Demo: `demo/platform.html` → *Setup Flows*, *System Map*, *Deployments*.

---

## 1. Setup Flows

### 1.1 What a flow is

A flow is an ordered list of **steps** picked from a shared **step library**.
Each step in a flow has:

| Field | Meaning |
|---|---|
| `key` | Library step, e.g. `doctors`, `medmaster` |
| `required` | Required steps gate **Go-live**; optional ones can be skipped |
| `module` | The step is hidden if the tenant doesn't have this module |
| `done rule` | How the tenant app decides the step is complete (auto-checked, never ticked by hand) |
| `nav` | The tenant screen the step opens |

Flow settings:

- **Gate go-live on required steps.** When the last required step is done, the
  tenant presses *Request go-live* and the platform is notified.
- **Reminder after N days stuck.** The Tenant Admin gets an email/WhatsApp
  nudge, and the tenant shows as *Stuck* in the console.
- **Onboarding specialist.** A platform team member is assigned to help.

Flows are **versioned**:

- Edit → *Draft* → **Publish** creates `v(n+1)`.
- Tenants already in setup keep their version.
- New tenants get the latest.

### 1.2 Default flows

`*` = required

| Hospital | Clinic | Medical Shop | Other / custom |
|---|---|---|---|
| Organisation profile* | Organisation profile* | Organisation profile* | Organisation profile* |
| Tax & GST* | Doctors & schedules* | Drug licence numbers* | Add employees* |
| Branches | Consultation fees* | Tax & GST* | Issue logins* |
| Departments* | Appointment slot rules* | Medicine master upload* | Billing contact & account* |
| Add employees* | Add employees | Opening stock* | Go-live check* |
| Assign roles* | Issue logins* | Suppliers | |
| Issue logins* | Prescription template* | Add employees | |
| Doctors & schedules* | SMS / WhatsApp / email* | Issue logins* | |
| Consultation fees & tariffs* | Patient payments | Pharmacy counters | |
| Appointment slot rules | Bill / invoice template | Bill / invoice template* | |
| Wards & beds* | Billing contact & account* | Patient payments | |
| Lab test catalogue | Go-live check* | Billing contact & account* | |
| Pharmacy counters | | Go-live check* | |
| SMS / WhatsApp / email* | | | |
| Patient payments | | | |
| Bill / invoice template | | | |
| Payroll setup | | | |
| Billing contact & account* | | | |
| Go-live check* | | | |

"Other" is the starting point for new kinds (Diagnostic Centre, Dental…):
**Duplicate** any flow, rename it, and assign it to tenants.

### 1.3 Designer screen

- **Left:** the flows (Hospital / Clinic / Medical Shop / Other) with version,
  step count and tenants using each.
- **Middle:** the selected flow's steps:
  - move up / down
  - required switch
  - remove
  - *Add step* from the library (only steps that fit the category and its modules)
- **Right:** **Preview as tenant**, the exact checklist the Tenant Admin will see.
- **Bottom:** **Tenants in setup**:
  - progress bar and current step
  - days in setup
  - *Stuck* flag
  - *Nudge* and *Assign specialist* actions
- **Publish** writes a new version. In the demo it is also handed to the
  hospital app, whose admin checklist then follows it.

Who: **Owner** edits and publishes. Everyone can view.

### 1.4 Tenant side

- The Tenant Admin's dashboard shows the published flow as a checklist:
  - *Next up* highlighted
  - done steps auto-detected
  - optional steps marked
- Other staff never see it.
- After go-live the checklist collapses into a "Setup complete" badge.

---

## 2. System Map (modules, functions, checkpoints)

### 2.1 Layers on the map

```
Edge ─▶ Core platform ─▶ Modules (clinical / pharmacy / billing / HR / platform) ─▶ Data & jobs ─▶ External services
DNS/TLS   Go API            Patients & EMR, Appointments, Prescriptions,        PostgreSQL (RLS)   SMS/WhatsApp
nginx     Tenant resolver   Lab & Radiology, In-patient, Pharmacy & POS,        Redis              Email
SPA       Auth & sessions   Billing & Payments, HR & Payroll,                   Asynq workers      Payment gateways
          RBAC/module gate  Notifications, Platform & Subscriptions             Object storage     Backups
```

- Each **node** = one deployable part or one Go package
  (`internal/appointments`, …).
- Each **edge** = a call or a data dependency.
- **Process overlays** highlight the path one business process takes through
  the nodes:
  - Tenant sign-in
  - OPD visit
  - Medical shop sale
  - Lab report delivery
  - Subscription payment

### 2.2 Node detail (click a node)

- **Functions** in that module (e.g. `bookAppointment()`, `dispense()`) with
  errors in the last 5 minutes and p95 time.
- **Checkpoints** with current value, threshold and status.
- **Depends on / used by**: what breaks if this node fails.
- **Owner team**, **package path**, **running version**.
- **Runbook**: the first steps to take when it alerts.

### 2.3 Checkpoints (what we watch)

| Kind | Example | Fails when |
|---|---|---|
| **Health** | `/healthz` of API, worker | 2 failures in a row |
| **Function error rate** | `pharmacy.dispense()` | > 5 errors / 5 min or > 1% of calls |
| **Latency** | API p95 | > 800 ms for 5 min |
| **Business invariant** | stock ledger balances, invoice numbers have no gaps, no double-booked slot | any violation |
| **Security invariant** | RLS self-test: a query without tenant context returns 0 rows | any row returned |
| **Queue** | Asynq queue depth, failed jobs | depth > 1,000 or failures > 20 / h |
| **External** | WhatsApp/SMS delivery, payment webhooks, email bounce | success < 95% |
| **Infra** | DB replication lag, disk, connections, cert expiry, backup age, restore test | lag > 30 s, disk > 85%, cert < 14 d, backup > 26 h |

Status rolls up:

- **checkpoint → node:** a node takes its worst checkpoint.
- **failing node → its callers:** marked *impacted*, amber dashed.

### 2.4 Alerts

- Every failing checkpoint opens **one alert** (no duplicates while open):
  - severity (Critical / Warning)
  - node and checkpoint
  - error signature (code failures)
  - start time
  - **affected tenants**
  - **suspect release** (if the failure started within 60 min of a deploy)
- States: **Open → Acknowledged (by whom) → Resolved** (auto when the
  checkpoint is green for 10 min, or manual with a note).
- Shown as:
  - red / amber nodes on the map
  - an alert strip on the System Map
  - a bell count
  - items on the Dashboard's *Needs attention* list
- Critical alerts also go to the on-call developer (email/WhatsApp; PagerDuty-style later).
- Tenants affected by a critical incident can get an automatic status banner
  ("Some WhatsApp messages are delayed").

### 2.5 How it is built (real system)

- **Instrumentation:** OpenTelemetry in the Go API and workers. Every module
  function is wrapped once (middleware / decorator), giving per-function counts,
  errors and latency, tagged with `tenant_id`, `module`, `release`.
- **Metrics & traces:** Prometheus (or VictoriaMetrics) + Tempo/Jaeger; logs to
  Loki. All self-hosted in Docker Compose to fit the VPS plan (Doc 04).
- **Checkpoints:**
  - rules in a `checkpoints.yaml` (name, query, threshold, node, severity, runbook)
  - evaluated every 30–60 s by a small Go `watchdog` service
  - results written to `checkpoint_results`, alerts to `alerts`
- **Business / security invariants:** scheduled SQL checks (Asynq jobs)
  writing results to the same tables.
- **Map:**
  - the node/edge list is generated from the module registry (each Go module
    declares its name, functions, dependencies)
  - the map can't drift from the code
  - the console reads `GET /platform/system-map` (nodes + live status)

### 2.6 Who sees it

| | Owner (Platform Admin) | Developer | Finance / Support / Viewer |
|---|---|---|---|
| System Map, alerts | ● | ● | — |
| Acknowledge / resolve alerts | ● | ● | — |
| Deployments: view | ● | ● | — |
| Deploy / promote / roll back | ● | ● | — |

No patient data is ever shown: errors carry `tenant_id` and ids only, never
names or clinical content.

---

## 3. Deployments

- **Environments:** Production (`ap-south-1`, India, for DPDP) and Staging.
- **Release:** version, commit, who/what deployed, time, release notes,
  migrations included.
- **Pipeline gates** (each is a checkpoint):
  1. build
  2. unit + integration tests
  3. migration dry-run on a copy
  4. **canary 10%** of tenants
  5. health checkpoints green for 10 min
  6. full rollout
- **Services:** API, worker, SPA, DB schema version, replicas healthy.
- **Rollback:** one click to the previous release. Migrations must be
  backward-compatible (expand → migrate → contract), so rollback never needs a
  DB restore.
- **Link to alerts:** an alert that starts within 60 min of a deploy is tagged
  *suspect: vX.Y.Z* and offers **Roll back**.

---

## 4. New tables

| Table | Fields |
|---|---|
| `setup_step_library` | key, title, desc, icon, module, nav, done_rule, categories |
| `setup_flows` / `setup_flow_versions` | category, label, version, steps[] (key, required), settings, published_by |
| `tenant_setup` | tenant, flow_version, done_steps[], started_at, golive_requested_at, specialist |
| `system_nodes` / `system_edges` | key, layer, package, functions[], owner_team (generated) |
| `checkpoints` | key, node, kind, query, threshold, severity, runbook |
| `checkpoint_results` | checkpoint, value, status, at |
| `alerts` | node, checkpoint, severity, signature, tenants[], release, status, ack_by, resolved_by, note |
| `releases` / `deployments` | version, commit, env, gates[], status, started/finished, by |

---

## 5. Build order

1. Step library + default flows + tenant checklist driven by the flow.
2. Module registry → generated system map (static first).
3. OpenTelemetry wrapper + Prometheus + watchdog → live checkpoint status.
4. Alerts (open/ack/resolve, affected tenants, notifications).
5. CI pipeline with gates, releases table, rollback, suspect-release tagging.
