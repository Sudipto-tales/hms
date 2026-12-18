# Status

**Current step:** 06–11 and 26a built, not user-tested: **Phase A (platform) is complete** pending the user's tests. 12a, 12b and 12c built, not user-tested. **04b and 04c built, not user-tested.** **04d built, not user-tested** (owner + two-code transfer, user's choice 2026-12-13). **14 built, not user-tested.** **21a built, not user-tested.** **13a and 13b built, not user-tested** (patients; health card + QR + print, files). **Phase B (records) is built.** **15 built, not user-tested** (appointments, OPD queue, live updates, waiting-room display, reminders). **15a built, not user-tested** (item list). **16a built, not user-tested** (consultations; 16 split into 16a/16b). **16b built, not user-tested** (prescriptions, paper Rx upload, print A4/A5). **17a built, not user-tested** (charges, bill builder, three designs; G35 taken as recommended, accountant still to confirm). **17b built, not user-tested** (counter payments, receipts, refunds, credit notes, day close). **17c built, not user-tested** (own gateways: Razorpay + local test gateway, payment links, counter QR, signed webhooks, payment sheet). **Step 17 is complete pending the user's tests** (the user's 2026-12-14 instruction ends here). **18 skipped for now (user 2026-12-14: skip steps needing accounts/credentials; user does them later).** **19a built, not user-tested** (lab test list + CSV, orders, samples + Code 128 labels; "As built (19a)" in i19). Also fixed two 17c leftovers that made `make check` red (payment-link QR polling → "Check payment" button; unused var). **19b built, not user-tested.** **19c built, not user-tested** (radiology: orders, scan + images, signed reports with versions, critical alerts + ack, 30-day patient link, consult + patient record; "As built (19c)" in i19; decisions in DEFERRED). **Step 19 (a, b, c) is complete pending the user's tests.** **20a built, not user-tested** (stock places, GRN/opening stock, transfers, adjustments/counts/write-offs with approvals, supplier returns, suppliers + dues + payments, purchase orders, batch recall, nightly ledger check; "As built (20a)" in i20a; decisions in DEFERRED). **20 built, not user-tested** (pharmacy counters + login, POS, prescription queue + dispensing to counter or patient's bill, returns, held bills, sales & slips, Schedule H1 register; "As built (20)" in i20; decisions in DEFERRED). **21 built, not user-tested** (admissions, transfers, discharge + signed summaries, nightly bed-day charges, live bed board, Emergency board with quick registration, on-call alerts, temporary records and merge). 21 committed `ce41497`. **21b built, not user-tested** (department requests, issues, use on patients; "As built (21b)" in i20a); not committed yet. **22 in progress**, split: 22a attendance, leave, shifts; 22b payroll and payslips. (19 split: 19a lab tests, orders, samples; 19b results, verification, report, critical alerts; 19c radiology). G30 decided: manual KYC. **Mode:** building. **Auto mode:** ON since 2026-12-11. **User 2026-12-14: continue until step 17 is done, take the recommended answer on every decision** (log each in DEFERRED; accounts/costs still only as a fake provider + manual test).
**User 2026-12-14 (2nd instruction):** auto mode through step 26 (20, 21, 21b, 22, 23, 24, 25, 26), one after another (no parallel worktrees). **Commit after each step** (branch `build/step-NN` → push → fast-forward main → push main; this overrides "auto mode allows no commits"). Decisions: payroll rates editable in settings (PF 12%+12% on basic ≤ ₹15,000; ESI 0.75%+3.25% when gross ≤ ₹21,000; PT by state, default West Bengal; TDS projected monthly on new-regime slabs; all marked for the accountant to confirm). Step 26 without VPS: map from code, per-function errors/latency, alerts, releases, suspect tagging; canary, Prometheus and rollback wait for 18. Hindi + Bengali drafted by Claude, marked "needs native review". G33: counter account, one session still applies (doc's recommendation). Final report at the end: manual tests and gaps.
**Before anything:** read [DEFERRED](./DEFERRED.md). Frontend notes: end of i02.
**Demo copied from:** commit `08b07fc`. If the demo changes, say which screens to update.

**Commit state:** **If a test run is ever cut off** (the laptop slept during one on 2026-12-16), run it again before trusting a failure. Everything up to 24 is committed (24 on `build/step-24`, merged to main). **Next: 25** (Setup Flows), then 26.

## Steps, in order
Start with what is listed; `CLAUDE.md` says when to read more. **Docs:** `i02` is an implementation file, `10` a design doc, `§` a section →
`tools/map sec 10 "3. Platform"`. **Demo:** `tools/map demo platform tenants`. This order wins over other files.

| Step | What | Docs | Demo blocks | Must be proven |
|---|---|---|---|---|
| **A. Platform** | | | | |
| 00 | Docker | i00 §5 | — | `hello-world` runs |
| 01 | Local stack, test setup | i01 | — | All services healthy |
| 02a | Platform sign-in, backend | i02 · 10 §3 | — | Sign-in, lock, sign-out, audit |
| 02b | Component kit, sign-in screens | i02 · 12 §1 | platform: `UI kit`, `renderNav`, `loginView`; `demo/platform.html` | Owner signs in with a code |
| 03 | Hospitals, isolation | i03 | platform: `tenants`, `reasonModal` | Hospital A can't read hospital B |
| 05 | Plans, modules, kill switch | i05 · 14 §2 | platform: `plans`, `moduleEditor` | Module off → menu gone, API 403 |
| 04a | Hospital sign-in, Tenant Admin only | i04 · 12 §2 | `demo/index.html`, `demo/verify.html`; auth: `otpBoxes` | Admin verifies a new device |
| 06 | Wizard, theme, details | i06 | platform: `new`, `themeEditor`, `drawPreview`, `tenant` | New hospital has its own logo |
| 07 | Channels | i07 · 07 | pages-ops: `renderChannels` | Test message sent |
| 08a | Subscriptions, invoices | i08 · 08 §6 | platform: `subs`; pages-admin: `renderSubscription`, `openRenew` | Expired → Renew screen only |
| 08b | Payments, receiving accounts | i08 · 08 §7 | platform: `payments`, `verifyPayment`, `accounts` | Proof → verify → extended |
| 08c | Plan change billing (upgrade once paid, downgrade at renewal) | i08 (end) · 11 G11 | platform: `change-plan`; pages-admin: `changePlan` | Upgrade applies only after the difference is paid |
| 09 | Password reset, persona | i09 | platform: `requests`, `personaDialog` | Reset in 5 min; persona read-only |
| 10a | Usage | 14 §5 | platform: `tenant` (meters) | Upload raises storage used |
| 10 | Dashboard, team, audit | i10 | platform: `dashboard`, `team`, `audit` | Each role sees its own menu |
| 11 | System Check | i11 · 13 | platform: `system` (style only) | Worker stopped → red |
| 26a | Deployments page | 14 §4 (A13) | platform: `deploys` | Live version shown |
| **B. Records** | | | | |
| 12 | Settings, departments | i12 | pages-ops: `renderSettings`; pages-care: `renderDepartments`; pages-admin: `renderAccount` | Department added |
| 04b | Staff, roles, branch-scoped permissions, staff sign-in (username or email), first password (link or slip) | i04 ("04b scope") | admin: `renderEmployees`, `wizBody`, `renderRoles`, `renderRoleEditor`; app: `renderBranchMenu` | Role limits what staff can do |
| 04c | Staff OTP self-reset, password expiry, staff support consent, login requests, Account "Owner & security" | i04 ("04c scope") · i09 end | admin: `doAction` (`request-login`); pages-admin: `renderAccount` | Staff resets own password by OTP |
| 04d | Owner of the hospital, transfer with a code to both people | i04 ("04d") | pages-admin: `renderAccount` (owner) | Transfer needs both codes |
| 14 | Doctors | i14 | app: `renderDoctors`; pages-care: `renderSchedules` | Leave removes slots |
| 21a | Wards and beds | i21 | pages-ops: `renderBeds` | Bed added, blocked |
| 13 | Patients | i13 | pages-care: `renderPatients`, `renderRegister`, `openPatient` | Register and find |
| **C. Daily work** | | | | |
| 15 | Appointments | i15 | pages-care: `renderCalendar`, `renderQueue` | Book → check in |
| 15a | Item list | i20a | pages-shop: `tabItems` | Upload and search |
| 16a | Consultations: vitals, notes, ICD-10, sign, addenda | i16 | pages-care: `renderConsult`, `encounterHTML` | Signed record can't change |
| 16b | Prescriptions: e-Rx from the item list, print A4/A5, paper Rx upload, send to pharmacy | i16 | pages-care: `renderRx`, `rxSheet`, `openRxComposer`; pages-rxscan: `openUpload` | Rx prints on A4 and A5 |
| 17a | Charges, bill builder | i17 | pages-ops: `renderBilling`; pages-invoice: `classic`, `minimal`, `modern` | Unticked charge stays unbilled |
| 17b | Counter payments, receipts, refunds, credit notes, day close | i17 | pages-ops: `inv-pay`, `inv-refund`, `bill-dayend` | Book → see doctor → pay |
| 17c | Gateways, payment links, payment sheet, webhooks | i17 | pages-admin: `renderGateways`, `renderSheet`, `renderLinks` | Same webhook twice → one payment |
| 18 | Launch | i18 | — | Full check on staging; restore tested |
| 19a | Lab tests (catalogue, CSV), orders from consultation or lab desk, charges, samples + barcode labels | i19 | pages-care: `renderLab`, `enc-lab` | Order posts a charge; sample has a barcode |
| 19b | Results with age/sex flags, verify & release, versions, report print + secure link, critical alerts | i19 | pages-care: `openResults`, `lab-report`, `renderClinical` (critical) | Unverified results never released |
| 19c | Radiology orders, worklist, report editor, critical finding | i19 | pages-care: `renderRad` | Critical finding alerts the doctor |
| 19 … 26 | Growth: 19, 20a, 20, 21, 21b, 22, 23, 24, 25, 26 | the step's file | look up in INDEX-demo.md | its "Client demo" |

## Done
| Step | Date | Auto checks | User tested | Notes |
|---|---|---|---|---|
| 24 (24a, 24b, 24c) | 2026-12-18 | 8 of 8 | not yet | Read "As built (24a/b/c)" in i24: widgets in `HomePage.tsx`; module facts for analytics; a module rings the bell with `personal.Bell` after commit, no patient names. Hindi/Bengali partial, need native review |
| 23 | 2026-12-17 | 8 of 8 (lint re-checked after a gofmt fix) | not yet | Read "As built (23)" in i23: portal `Guard`; other modules are read through their own portal functions. Hospital must add template `portal_code` |
| 22 (22a, 22b) | 2026-12-17 | 8 of 8 | not yet | Read "As built" in i22: `hr.MonthOf`/`LockMonth`, payslips are snapshots. **Payroll rates and `sample.csv` need the accountant before a real run.** Message templates are listed in DEFERRED |
| 21b | 2026-12-16 | 8 of 8 | not yet | Read "As built (21b)" in i20a: `inventory.Send/Take`, charge source `item_use` |
| 21 | 2026-12-15 | 8 of 8 | not yet | Read "As built (21)" in i21: any new module storing `patient_id` adds a mover in `internal/movers`; live streams via `internal/live`. Hospital must add template `er_alert` |
| 20 | 2026-12-14 | 8 of 8 | not yet | Read "As built (20)" in i20: pharmacy money is outside Billing's day close; sales with a patient set `patient_id` on ledger rows. Perm `schedule_h:read` (DB perm names allow no digits) |
| 20a | 2026-12-14 | 8 of 8 (go-tests re-run after /tmp ran out of space) | not yet | Read "As built (20a)" in i20a: `inventory.Apply`/`FEFO`; ledger `ref_type` list is a CHECK, extend it per new kind. Committed `0ab09a5` |
| 19c | 2026-12-14 | 8 of 8 (go-tests re-checked after a role-clone test fix) | not yet | Read "As built (19c)" in i19. Hospital must add templates `rad_critical`, `rad_report`; Radiology is in Hospital Pro |
| 19b | 2026-12-14 | 8 of 8 | not yet | Read "As built (19b)" in i19 before 19c: reuse the report link, critical alert and ack patterns. Hospital must add templates `lab_critical`, `lab_report` |
| 19a | 2026-12-14 | 8 of 8 (lint re-checked after a gofmt fix) | not yet | Read "As built (19a)" in i19 before 19b: results go in a new table and copy the range used |
| 17b | 2026-12-14 | 8 of 8 (lint re-checked) | not yet | Payments ledger, receipts, refunds, credit notes, day close: read "As built (17b)" in i17 |
| 17a | 2026-12-14 | 8 of 8 (370 frontend tests; lint re-checked) | not yet | Read "As built (17a)" in i17: `billing.VisitDone` hook, charges table is the only way onto a bill. **G35 still needs the accountant** |
| 16b | 2026-12-14 | 8 of 8 (361 frontend tests; lint and a load-timeout re-checked) | not yet | Read "As built (16b)" in i16: `prescriptions` status moves only forward for pharmacy (20) |
| 16a | 2026-12-14 | 8 of 8 | not yet | Read "As built (16a)" in i16: `encounters.Get`, `DiagnosisOf` for billing |
| 15a | 2026-12-14 | 8 of 8 | not yet | Read "As built (15a)" in i20a: `inventory.Search/Get` |
| 15 | 2026-12-14 | 8 of 8 (326 frontend tests; lint fix re-checked) | not yet | Read "As built (15)" in i15 before 16/17: `appointments` statuses, `queue:run`, live stream topic per branch |
| 13b | 2026-12-14 | 8 of 8 (315 frontend tests) | not yet | Card page `/card` is public; the QR token opens the record for signed-in staff |
| 13a | 2026-12-13 | 8 of 8 (309 frontend tests) | not yet | Read "As built (13a)" in i13: `patients.Get` for other modules |
| 21a | 2026-12-13 | 8 of 8 (299 frontend tests) | not yet | Read "As built (21a)" in i21 before 21: only an admission sets a bed occupied |
| 14 | 2026-12-13 | 8 of 8 (290 frontend tests) | not yet | Read "As built (14)" in i14 before 15: `doctors.Service.Slots` gives free slots before bookings |
| 04d | 2026-12-13 | 8 of 8 (283 frontend tests) | not yet | Owner = `users.owner` (one per hospital, DB-enforced); transfer in `owner.go`, codes via template `ownership_code` or HMS email |
| 04c | 2026-12-13 | 8 of 8 (282 frontend tests) | not yet | Staff OTP reset: Staff/Admin paths, stand-in in Redis (`staffreset.go`). Hospital template `password_reset` for SMS/WhatsApp |
| 04b | 2026-12-13 | 8 of 8 (277 frontend tests) | not yet | Read "As built (04b)" in i04 before any hospital route, page or branch-owned table |
| 12c | 2026-12-13 | 8 of 8 (266 frontend tests) | not yet | Hospital re-auth: `.Again()` on hospital routes works now (ReauthDialog). Console perm `kyc:verify`. Bank number only through `crypto.Box` owner `bank:<tenant>` |
| 12b | 2026-12-12 | 8 of 8 (258 frontend tests) | not yet | Prices: `settings_tariffs`; bills (17) copy price and tax per line |
| 12a | 2026-12-12 | 8 of 8 (248 frontend tests) | not yet | Read "As built (12a)" in i12 before 12b/12c; checklist steps via `settings.Register` |
| 26a | 2026-12-12 | 8 of 8 (242 frontend tests) | not yet | Deploy script must set `APP_VERSION`, `APP_COMMIT`, `DEPLOYED_BY` (step 18) |
| 11 | 2026-12-12 | 8 of 8 (238 frontend tests) | not yet | New module checks: `sys.Register` in the module's own code; scheduled jobs wrap in `syscheck.Job` |
| 10 | 2026-12-12 | 8 of 8 (222 frontend tests) | not yet | Never add `refetchInterval` to a signed-in page (`lib/polling.test.ts`) |
| 10a | 2026-12-12 | 8 of 8 (201 frontend tests) | not yet | `usage.Room` before recording any hospital upload; `modules.Gate` counts feature use |
| 09 | 2026-12-12 | 8 of 8 (195 frontend tests) | not yet | Read the end of i09 before adding any hospital write route (`.Own()`?) |
| 08c | 2026-12-12 | 8 of 8 (180 frontend tests) | not yet | Read the end of i08 before any plan or money change |
| 08b | 2026-12-12 | 8 of 8 (176 frontend tests) | not yet | Read the end of i08 before 08c or any money change |
| 08a | 2026-12-12 | 8 of 8 (164 frontend tests) | not yet | Seller details: console Settings → Invoicing (user, 2026-12-12). Read the end of i08 before 08b |
| 07 | 2026-12-12 | 8 of 8 (147 frontend tests; one older test flaky, see DEFERRED) | not yet | Read the end of i07 before sending any message |
| 06 | 2026-12-12 | 8 of 8 (140 frontend tests) | not yet | Files: Amazon S3 Mumbai (RustFS locally). Read the end of i06 before storing any file |
| 04a | 2026-12-11 | 8 of 8 (117 frontend tests) | not yet | Read the end of i04 before adding hospital routes or pages |
| 05 | 2026-12-11 | 8 of 8 (89 frontend tests) | not yet | Read the end of i05 before adding hospital routes, branches or logins |
| 03 | 2026-12-11 | 8 of 8 | yes, 2026-12-11 | Read the end of i03 before writing any hospital table or route |
| 02b | 2026-12-11 | 8 of 8 (49 frontend tests) | yes, 2026-12-11 | Kit in `frontend/src/ui`; all parts at `/kit`, local only |
| 02a | 2026-12-11 | 8 of 8 | yes, 2026-12-11 | Test standard for forms, CRUD, input: Doc 14 §2.1 |
| 01 | 2026-12-11 | passed when built | not yet | Manual test is in DEFERRED |
| 00 | 2026-12-11 | — | — | Docker 29.10.2. Old terminals need a re-login for the `docker` group |

## Waiting for the user
| Before | Needed |
|---|---|
| 17a | Accountant confirms GST (G35) |
| 18 | Real domain, VPS access; the S3 bucket in Mumbai (see DEFERRED) |
| 04b, 13 | `make seed-demo` (G22): can't exist before hospitals, staff and patients do |
