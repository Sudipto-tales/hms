# Deferred

Filled in auto mode. Nothing here blocks the next step. Delete a row once the user settles it.

## Decisions taken, change if you disagree
| Step | Decision | Why | Cost to change |
|---|---|---|---|
| 24c | The assistant is a fixed list of questions in the browser: it opens pages, sends nothing and looks up no records | G32's recommendation; a real AI one needs a DPDP review first | Low |
| 24c | Media storage is only a link to the person's own folder, opened from the account menu; HMS uploads nothing to it and warns against shared folders | As the demo; no account needed, no patient data leaves by itself | Low |
| 24c | Bell rings: the approver for a leave request, the person for leave, correction, swap, roster and payslip; the ordering doctor for lab and imaging reports; the store for item requests; the stock keeper for low stock (nightly, not again while unread). Admins only when nobody else holds the right. No patient names; kept 90 days | Patient data stays on its own page | Low |
| 24c | The helper button is hidden on the pharmacy counter page | It would cover the Pay button | Low |
| 24a | The home page follows permissions, not the role's name: admins and branch managers get the overview, then doctor, pharmacy, front desk, finance, HR, lab, imaging, store, ward, and My Work for the rest | Hospitals make their own roles | Low |
| 24a | Attendance on the HR home is grouped by job, not department | Department names need `settings:manage` | Low |
| 24b | Revenue counts a credit note or return on the day it was made, not the day of the bill; the finance home's 14-day chart leaves credited bills out altogether | Past days must not change | Low |
| 24b | CSV and PDF are made at once, not by a worker job | The daily totals make it fast enough | Low |
| 23 | Access follows the registered phone number, live: everyone registered with it is shown. If nobody is any more, the account sees nothing, family links included | Doc 23 "automatic by registered phone"; a changed number must end access | Medium |
| 23 | An unknown number gets the same answer as a known one; only no message is sent | Nobody can find out who is a patient | Low |
| 23 | Code limits: 5 minutes, 5 tries, 60 s between codes; 3 per 15 minutes and 10 a day per number; 30 asks and 60 tries per 15 minutes per IP | Doc 23 asks for limits without numbers | Low |
| 23 | Family members are asked for by MRN + relation and approved at the desk (new perm `portal:approve`, receptionist by default); at most 5 waiting and 10 a day | Doc 23 "manual approval" | Low |
| 23 | Online booking: at most 3 upcoming per patient, one per doctor per day, 60 days ahead. Nothing is paid at booking | Keeps slots from being hoarded | Low |
| 23 | Each bill is paid on its own; one payment page per bill and amount, valid 24 h | No double payment | Low |
| 23 | Opening records is audited once per sign-in and patient, and each report, bill and page each time | Readable log, still complete for documents | Low |
| 23 | "Download" opens the sheet and the print window (Save as PDF); no PDF is made on the server | Same as every other print in HMS | Medium |
| 23 | A portal sign-in ends after 30 idle minutes, 12 hours at most; several devices may be signed in at once | Family phones are shared | Low |
| 22b | Income tax is the new regime only, worked out on the whole year and spread over the months left; pay from before HMS or another employer is typed in per person. **The default rates and the 10-employee sheet still need the accountant** (the payroll page reminds until someone is named as the checker) | User's decision 2026-12-14 | Low |
| 22b | Pay runs go month by month, never a future month, never skipping one; the first may be up to 2 months back. Process → approve → publish; before publishing it can be sent back | Nothing is paid twice or forgotten | Medium |
| 22b | New perm `payroll:approve` (only Tenant Admin by default); whoever processed a run can't approve it, except an Admin. Nobody changes their own pay, except an Admin | Two people on money; a small hospital may have one admin | Low |
| 22b | Running payroll needs the permission at **every** branch; a branch's HR sees and edits only its own people's pay | One run per hospital | Medium |
| 22b | Unpaid days = attendance's count (leave without pay + unexplained absence) + days before joining or after the last working day. HR may set the number per person and month, with a reason | Doc 22 | Low |
| 22b | Pay is whole rupees; loss of pay = unpaid days ÷ calendar days of the month, on each pay part; PF and tax round to the nearest rupee, ESI up | Common practice, ask the accountant | Low |
| 22b | PF, ESI, professional tax and TDS lines only; the hospital's own PF/ESI share is shown, not added to the salary | Demo + user's decision | Low |
| 22b | Bank file = a plain NEFT CSV (name, account, IFSC, amount) after approval, with the password again and audited; account numbers are stored encrypted and leave the server only there | Every bank's format differs | Low |
| 22a | Nobody is absent before "Count attendance from" (the day HR was first used); job types can be exempt from checking in | Old months would be all absences | Low |
| 22a | Coming late never cuts pay; a missing check-out counts as present and is flagged; an unexplained absence is unpaid | Demo text; HR can override in the pay run | Low |
| 22a | A published shift beats the weekly day off and holidays | Hospitals run every day | Low |
| 22a | Leave year = calendar year; someone joining mid-year gets a share by months; carry-over up to the type's limit | Common norm | Medium |
| 22a | Nobody decides their own request, except a Tenant Admin. Attendance rules, leave types and shift types need the permission at every branch | Least power | Low |
| 22a | Roster cell is a dropdown, not the demo's click-to-cycle | Keyboard, touch and fewer mistakes | Low |
| 21b | A use on a patient is charged at the batch's **MRP** (GST taken out of it), like pharmacy sales; items marked not chargeable, or with no MRP, aren't charged and the screen says so | Same price wherever the item is used | Medium |
| 21b | A wrong use is **reversed** with a reason (stock back, charge cancelled); once billed it is refused, Billing gives a credit note | Issued bills never change | Low |
| 21b | Issued items are in transit until the ward presses Receive; a shortage needs a note | Doc i20a rule 5 | Low |
| 21b | The store may issue part; the rest stays open until issued or closed with a reason | Common in hospitals | Low |
| 21b | Only wards and labs (stock places) ask and use; OPD, ER or OT get a stock place of type Ward | Existing place types | Low |
| 21b | New perms: nurse and lab technician `item:request` + `item:use`; store keeper and pharmacist `item:issue`; the usage report needs `stock:view` | Least power | Low |
| 21 | Bed-days counted by the **midnight census** (IST): one day per midnight in a bed, charged at that ward's price; a same-day discharge counts 1 day | Indian hospital norm; one rule for every ward | Medium: ask the accountant |
| 21 | Bed charges post nightly (00:05 IST, job `ipd:bed_days`) and on discharge, each day once (ref = admission + date): re-running adds nothing | Safe to re-run (Done when) | Low |
| 21 | A ward with no price posts nothing for those days; discharge says which wards | Never guess a price | Low |
| 21 | Discharge home or referred needs a signed summary; left against advice and died don't (an LAMA/death note is in the ER/clinical record) | Doc 21 + demo | Medium |
| 21 | Discharge summary: append-only versions; amending needs a reason; the newest is printed with "amended, version N" | Signed records are never edited | Low |
| 21 | Discharge does not wait for the bill to be settled; billing sees the charges and settles later | Demo has no settle-first rule | Medium: some hospitals block discharge until paid |
| 21 | Unknown ER patient = a **temporary** patient record ("Unknown male (~30)", no phone); merging moves every module's rows to the real patient, can't be undone, needs `patient:merge` + password | Doc 21 | Medium |
| 21 | Merge moves signed/issued rows (bills, Rx, results) by allowing only `patient_id` to change, inside a DB-flagged merge transaction | Records stay unedited otherwise | Medium |
| 21 | ER alert for P1/P2 goes to the branch's on-call doctor via template `er_alert` (purpose alert); no on-call set → board warns | Doc 21 | Low |
| 21 | New perms `discharge:sign` (doctor role), `patient:merge`; doctor role also gets `emergency:manage` | Least power | Low |
| 20 | Pharmacy = a row on an existing stock place of kind pharmacy, with an optional **counter login** chosen from staff logins (role "Pharmacy account"); that login works only at its pharmacy and is blocked while paused (admins may still bill, as the demo). G33 taken as recommended: one session per account still applies | Doc i20, G33; creating logins stays in Staff | Low |
| 20 | A pharmacy sale is its **own slip** (`PHB-000001`, own payments/refunds) or goes to the patient's **charges** (one charge per sale line, source `pharmacy`, rate = taxable value, GST = item rate), never both. Counter money is not in Billing's day close; Sales & Slips shows the pharmacy's day | Walk-ins have no patient record, bills need one | Medium |
| 20 | MRP includes GST: line amount = qty × batch MRP − discount; taxable = amount ÷ (1 + GST); total rounds to the rupee when Settings › Tax says so. A charged line can differ from the bill's own tax by ≤ 1 paisa | Indian MRP rule | Low |
| 20 | Batches are always picked earliest-expiry first by the server; the demo's per-line batch picker is not built (shown as info only) | Doc rule FEFO | Low |
| 20 | Discount: one bill-level % (0–20, as the demo) applied to every line, only with `invoice:discount` | Existing permission | Low |
| 20 | Schedule G/H/H1/X need the prescriber's name; H1 and X also the patient's name, and are written to `h1_register` (X treated like H1) | Drugs & Cosmetics Rules | Low |
| 20 | Returns: counter sale → any quantity, refund by cash/UPI/card, never more than paid (round-off included); sale on the patient's bill → whole lines only and only while unbilled (charge cancelled), else credit note in Billing | Money safety | Low |
| 20 | Held bills are kept on the server (max 20 per counter), stock re-checked on charge | Survive reloads | Low |
| 20 | New perms `pos:sell`, `pos:return`, `schedule_h:read`, `pharmacy:admin`; Pharmacy account role gets the first three | — | Low |
| 20a | One stock batch per GRN line (same batch number from two invoices = two rows, own cost). Cost and MRP kept per base unit in 1/100 paise, cost without GST; GST per line, default the item's rate | Exact cost per tablet for FIFO value and returns | Medium |
| 20a | Stock places per branch (store/pharmacy/ward/lab), managed by `item:manage` on a Stock Places page; closing a place with stock is refused | Doc i20a rule 1; no demo screen | Low |
| 20a | Approval limits per hospital in `inventory_settings`: purchase orders above **₹50,000** and adjustments/write-offs/count differences above **₹2,000** (gross value at cost) need a different person (`purchase:approve` / `stock:approve`); changed by `settings:manage` | Doc rule 8 gives no number | Low |
| 20a | Adjustments, write-offs and stock counts share one `stock_adjustments` table with lines; under the limit they post at once | One approvals list | Medium |
| 20a | Transfers: sent → in transit → received at the destination; a shortage is recorded on the line with a note, no approval; expired stock can't be transferred | Doc rule 5 | Low |
| 20a | Opening stock is a GRN kind with no supplier/GST and needs `stock:adjust` | Starting balances without fake invoices | Low |
| 20a | Supplier dues = GRN totals − debit notes − payments; a payment above what is owed is refused (no advances); returns to supplier need no approval | No advances asked for | Low |
| 20a | Batch recall shows patient names/MRN only to users with `patient:read`, and is audited | Patient data | Low |
| 20a | Nightly `inventory:reconcile` (02:30 IST) only reports ledger mismatches to System Check; it never repairs | Stock comes from the ledger | Low |
| 20a | New system role **Store Keeper**; Accountant gets `stock:view`, `supplier:pay`, `purchase:approve`; Pharmacist gets receive/transfer/adjust/purchase:create. Existing hospitals' custom roles are not changed | Sensible defaults | Low |
| 20a | No PO print / WhatsApp send yet | Needs WhatsApp (18) | Low |
| 19c | Radiology is its own module (`radiology`, in Hospital Pro, not Standard). New permissions `rad:order`, `rad:read`, `rad:work` (scan, images), `rad:report` (sign); new roles **Radiographer** and **Radiologist**. New hospitals' Doctor and Receptionist roles get `rad:order` + `rad:read`; existing hospitals keep their roles as they are (the admin adds them) | Like lab; seeded roles never change once a hospital has them | Low |
| 19c | One order = one study (modality X-Ray/CT/MRI/USG/Other + body part text), billed as one price-list service (required with Billing on), with slot date-time, room (default per modality), contrast yes/no. Numbers `RAD-000001`. Charge posted at order (source `radiology`); cancel only before the scan, with its unbilled charge | Demo rad-new; i19 billing rule | Low |
| 19c | Statuses scheduled → scanning → awaiting report → reported, or cancelled; forward only (database trigger). Images: JPG/PNG/PDF up to 10 MB, 12 per study, uploaded while scanning or awaiting report; staff open each by a short signed link (audited). No DICOM/PACS | No PACS account; same as paper Rx pages | Medium |
| 19c | Report: findings + impression + critical box, signed by `rad:report`; never edited. A later version (addendum/correction) needs a reason; the print shows the newest one with "Amended report (version N)". First signature completes the study and sends the patient's 30-day link (`/imaging#token`, report text only, no images; template `rad_report`, purpose Reports). A critical box alerts the ordering hospital doctor (`rad_critical`, purpose Alert: doctor, patient, mrn, study, impression, order, hospital) and puts it on the Radiology page's critical card until a doctor (`rad:order`) acknowledges | User's lab choices applied to imaging; demo rad-report | Low |
| 19c | Patient record gets an Imaging tab; the consultation gets "Order imaging" and "Imaging of this visit" | Demo openPatient | Low |
| 19b | Results: each save is a new version (`lab_results`), each line copies the range it was judged against. The range is the first that fits the patient's sex and age **at collection** (age from the date of birth; a range with an age limit never fits a patient without one). Flags: L/H outside normal, LL/HH beyond critical limits, A when a text isn't the normal answer | i19 "corrections are new versions"; age/sex flags | Medium |
| 19b | Enter (`lab:result`) from Processing or Awaiting verification; verify (`lab:verify`) releases the newest version only. The same person may enter and verify (one-pathologist labs); both are audited by name | Small labs have one pathologist | Medium |
| 19b | A released report is corrected only by `lab:verify`, with a reason: a new verified version; the old one stays in the history; the report says "Corrected report (version N)". A correction doesn't re-send the patient's message (the link shows the new version); a critical value in it alerts the doctor again | i19 rules | Low |
| 19b | The patient's message (purpose Reports, template `lab_report`, data name/order/link/days/hospital) goes once per order, when its last test is released or cancelled. Critical alert: purpose Alert, template `lab_critical` (doctor, patient, mrn, test, line, value, flag, order, hospital), to the ordering hospital doctor's phone/email; an outside doctor or self request gets none (the lab is told to call) | Doc 07 purposes | Low |
| 19b | Critical results card on the Lab page: the branch's unacknowledged criticals of the last 7 days (newest version only); acknowledge needs `lab:order` (doctors, front desk). Report link opens `https://<hospital>/report#token`: the token is after # so it never reaches server logs, and the page sends it in a POST body | Demo renderClinical; no-logs rule | Low |
| 19b | Report print: A4 from the browser on the letterhead (Settings › Account details), not a worker PDF. Patient record gets a Lab tab | Same as Rx and bills | Low |
| 19b | **User 2026-12-14:** the patient's report link is the link only (no extra code), valid 30 days | User's choice (recommended was link + last 4 mobile digits) | Low |
| 19b | **User 2026-12-14:** critical values alert the ordering doctor at entry (before verification), message with patient name, MRN, test, line and value; the app also lists criticals | User's choice, as recommended | Low |
| 19a | Step 19 split in three: **19a** test list (CSV), orders, samples + barcodes; **19b** results with flags, verify & release, report, critical alerts; **19c** radiology | Size, like 16 and 17 | Low |
| 19a | A test's report lines and reference ranges (by sex, age from/to as 30d/6m/18y; low/high, critical low/high) live on the test as JSON; the first range that fits is used. Price = one service of Settings › Service prices (no second price list). Tests are stopped, never deleted; past orders copy code, name, section and sample | Doc i19 "copy what you used"; prices already have tax and branch overrides | Medium |
| 19a | New permissions `lab:result` (collect samples, enter results: Lab Technician, Pathologist) and `lab:setup` (test list: Pathologist, Admin). New system role **Pathologist** (verifies and keeps the test list). Receptionist and Doctor get `lab:order` + `lab:read` | Doc 02 roles | Low |
| 19a | Orders: from a consultation (the consultation's doctor is the orderer, the visit groups the bill) or at the lab desk (a hospital doctor, an outside doctor's name, or the patient's own request). Numbers `LAB-000001` per hospital, samples `S00000001`. With Billing on, each test posts its charge at once at the branch price; a test whose service is off can't be ordered | i19 "order items post charges" | Low |
| 19a | One tube per order per sample kind: collecting one test collects every test of that order taking the same sample, under one barcode (Code 128). Labels print from the browser at 50 × 25 mm (thermal roll), no label-printer driver | Demo "Print barcode labels" | Low |
| 19a | Only a test not yet collected can be cancelled (`lab:order`, reason); its unbilled charge is cancelled with it, a billed one needs a credit note. Statuses only move forward (database trigger) | Ledger rules | Low |
| 19a | Worklist = this branch's tests not finished, plus those released or cancelled in the last 3 days. "Enter results" / "Verify & release" buttons come with 19b | Demo renderLab | Low |
| 16 | Step 16 split in two: 16a consultations (EMR), 16b prescriptions and paper Rx | Size, like 13a/13b | Low |
| 16a | A consultation opens only from a visit that is with the doctor (or already completed), and only the visit's own doctor writes, signs and adds addenda. Signing needs ≥1 ICD-10 code, saves the last draft and completes the visit in the queue. One set of vitals per visit, kept on the consultation (not a separate vitals table) | Demo; Doc 02 lists vitals separately but nurses' vitals come with IPD (21) | Medium |
| 16a | New permission `encounter:read` (view records; Doctor and Nurse roles), `encounter:write` now means write & sign. Every open of a record is audited (`encounter.viewed`); audit details never hold clinical text | i16 Done when | Low |
| 16a | ICD-10: a platform table seeded with ~190 codes common in Indian OPDs (WHO ICD-10 titles). No full list yet | No offline copy of the WHO list | Medium |
| 16a | Signed = frozen by database triggers (encounters, diagnoses, addenda) that refuse UPDATE/DELETE even for the table owner; drafts use `rev` for "saved elsewhere meanwhile" | Doc 14 rule | Low |
| 16b | Prescriptions are their own module (`prescriptions`); typed ones are written and signed only by a doctor with clinical details, and are frozen by database triggers. Only the status may move forward (issued → sent → dispensed) for pharmacy steps | Doc 14 rule | Low |
| 16b | Medicines come from the item list (Inventory) when it's on; a listed medicine keeps its name as the list had it that day. Inventory off or medicine not listed → free text | i16 | Low |
| 16b | New permission `prescription:read` (Doctor, Nurse, Receptionist, Pharmacist roles). Front desk and nurses upload paper prescriptions (`prescription:upload`); "Written by" is one of the hospital's doctors or a named outside doctor | Demo rxscan | Low |
| 16b | Paper pages upload one by one (JPG, PNG, PDF; ≤10 MB, ≤10 pages), then one save attaches them; only the uploader can attach a page. Every view and page open is audited without clinical words | Same as patient files | Low |
| 16b | Numbers `RX-000001` per hospital. List shows the branch's last 7 days (a doctor sees their own); older ones on the patient record's Prescriptions tab | Demo | Low |
| 16b | Allergy check is a warning by drug family words, never a block | Doctor decides | Medium |
| 16b | "Send to pharmacy" and WhatsApp to the patient are not built: the pharmacy queue comes with step 20 | Pharmacy step owns the queue | Low |
| 17a | **G35 (accountant still to confirm):** tax comes per charge from Settings › Tax (consultation: the saved tax type whose name starts with "Consultation", else exempt SAC 9993). Bill title follows its lines: all exempt → "Bill of Supply", all taxed → "Tax Invoice", mixed → "Tax Invoice cum Bill of Supply". Billing needs the tax list saved first | G35 recommendation | **High: ask the accountant** |
| 17a | GST is always CGST + SGST (place of supply = the hospital, where the service is given); tax per line, half up to the paisa; total rounds to the rupee per Settings with a "Round off" line | GST law for services at a location | Medium |
| 17a | Numbers `INV-2627/00001` per branch per financial year (Settings prefix and FY start), no gaps (locked counter row). Branches after the first add their position: `INV-2627-2/00001`. The database also refuses a repeated number | GST: unique series, ≤16 characters | Medium |
| 17a | A completed visit posts its fee in the same transaction (appointments `OnComplete` hook → `billing.VisitDone`): follow-up fee if the same doctor's last visit was within their follow-up days; a ₹0 fee posts nothing | i17 "how" step 2; no outbox exists yet | Low |
| 17a | No draft bills: the biller ticks charges and issues in one step; the charge rows are locked, so two billers can't bill one charge. Bills and lines are frozen by triggers; charges can't be repriced or deleted | i17 rules | Low |
| 17a | Only this branch's charges go on this branch's bill. Discounts are per line, need `invoice:discount` and one reason per bill | i17 | Low |
| 17a | Print presets never save "Diagnosis"; it's ticked per bill by someone with `invoice:show_diagnosis` (Doc said `invoice:show-diagnosis`; permission names can't have "-"). Only `settings:manage` sets the default or deletes presets | i17 | Low |
| 17c | G27 taken as recommended: the hospital's own gateway, v1 **Razorpay** (payment links; the counter QR is a 20-minute link shown as a QR); Cashfree/PayU/PhonePe shown as "coming later". A **Test gateway** (fake, with its own pretend checkout page) exists only when `APP_ENV=local` and in tests | i17 "v1 = Razorpay"; user: accounts only as fake + manual test | Medium |
| 17c | Keys checked with the gateway before saving, sealed with the master keys (like channel credentials), write-only; the screen shows only the first 12 characters of the key id. Saving, default and off need `settings:manage` with a fresh password check | i17 Done when "keys never returned" | Low |
| 17c | Webhooks at `/api/v1/hooks/{slug}/pay/{gatewayId}` (hospital found from the path, not the browser origin), HMAC-SHA256 signature (Razorpay scheme); one payment per gateway payment id, so a repeated webhook changes nothing. Money that arrives is always recorded: if today is closed it goes on the next open day; if it overpays a bill, the bill shows paid and the extra can be refunded | i17 | Medium |
| 17c | Links are for a bill's due only (amount ≤ due); advances/deposits without a bill wait for IPD (21). No partial-pay links, no auto-reminders. Sending is "Share on WhatsApp" from the staff member's own phone (wa.me), not through notify | Notify templates for payments don't exist yet | Low |
| 17c | Payment sheet = online payments with the gateway's fee and GST from the webhook, net, CSV export (formulas defused). Settlements (UTR, bank) need Razorpay's settlement API: later | Demo has settlements | Low |
| 17c | New menu: Payment Links (`payment:collect`), Payment Sheet (`report:finance`), Payment Gateways (`settings:manage`) | Demo Payments group | Low |
| 17b | 17 split: **17b** counter payments, receipts, refunds, credit notes, day close; **17c** gateways (fake provider + Razorpay adapter), payment links, payment sheet, counter UPI QR, webhooks | Too big for one step, like 16 | Low |
| 17b | Payments ledger (`payments`: payment or refund, never edited or deleted). Bill status (due, part paid, paid, refunded, cancelled) is worked out from the ledger, not stored. A payment can't exceed what's due; a refund can't exceed what was paid in. Split payments = several payments | i17 "Money comes from ledgers" | Low |
| 17b | Receipt `RCT-2627/00001`, refund `RFD-…`, credit note `CN-…`: own gap-free series per branch per FY (non-main branches add `-2` etc.), like bills | i17 "Receipt / credit note: own series" | Medium |
| 17b | Refunds: own route, `payment:refund`, reason required, method chosen (demo had none; the ledger needs it). Credit note (`payment:refund`): only when nothing net is paid; cancels the bill and puts copies of its charges back as unbilled ("rebill") | i17 rules | Medium |
| 17b | Day close (`report:finance`) per branch per IST day: snapshot of the report, cash counted and note; after that the branch can't take payments, refunds or issue bills dated that day. Today or an earlier open day only. Receptionist gets `payment:collect`; closing stays with Accountant/Admin (a hospital can give `report:finance` to a custom role) | Demo: Amit closes; report:finance is broad | Medium |
| 17b | Receipts print from the browser (A5 slip, no demo screen: built from the kit), not a worker PDF; "receipt sent on WhatsApp" waits for notify templates | Same as bills and Rx | Low |
| 17a | New permissions `charge:add` (Receptionist, Accountant), `charge:cancel`, `invoice:discount`, `invoice:show_diagnosis` (Accountant) | i17 | Low |
| 16a | Patient record gains a Visits tab (consultations list) | Gap from 16a | Low |
| 15a | Item upload is CSV only (Excel: Save As › CSV UTF-8), up to 2 MB / 5,000 rows; rows matched by item code (new code added, known code updated); any wrong row → nothing imported, up to 100 problems listed by row and column. Download CSV is the template and a full export | No xlsx parser on the server | Low |
| 15a | GST per item is one of 0/5/18/40 % (GST 2.0 slabs); schedule OTC/G/H/H1/X for medicines only; at most 2 pack sizes (the CSV has two pack columns). Items are stopped, never deleted | Safe default | Low |
| 15a | New permissions `stock:view` (see the list) and `item:manage` (add, edit, upload); system role Pharmacy account gets both | i20a | Low |
| 15 | No double booking: unique index on (hospital, doctor, start) for every status but cancelled; booking and moving also take a per-doctor-day lock. The "business-invariant check in step 11" isn't built: step 11 has no such framework, and the index makes the case impossible | i15 rule | Low |
| 15 | Bookings must hit one of the doctor's real slots (doctors.Slots). Walk-ins book a free slot today and are checked in at once with a token. "Online" is kept for the patient portal; staff choose desk, phone or walk-in | Simple, no overbooking | Low |
| 15 | Tokens count per doctor per day (1, 2, 3…), given at check-in. Call next takes the lowest waiting token; calling a patient completes whoever was with that doctor (as in the demo) | Demo behaviour | Low |
| 15 | New permission `queue:run` (call in, complete), given to Receptionist and Doctor system roles; check-in and no-show use `appointment:create`. Existing hospitals get it when the API starts (SeedAllRoles) | Doctors had no appointment:create | Low |
| 15 | Live updates: Server-Sent Events, one Redis channel per branch carrying only "changed"; each screen reloads with its own permissions. Streams end after 25 s (router timeout 30 s) and the browser reconnects and reloads (decides Doc 11 G24 for the queue) | G24 | Low |
| 15 | Waiting-room display: `/display/<token>`, no sign-in; the token is the branch id sealed for this hospital (crypto.Box), never expires; shows token numbers, doctor, specialty and room only. To revoke a link: rotate the master key (no per-link revoke yet) | DPDP: no names | Medium |
| 15 | Reminders: "Send confirmation and reminders" per booking (on by default) is the patient's opt-in; the channel is the hospital's route for purpose `appointment` (WhatsApp/SMS/email). Templates `appointment_booked`, `appointment_reminder`, `appointment_moved`, `appointment_cancelled` with {{name}} {{doctor}} {{date}} {{time}} {{hospital}}. Reminder job every 10 min sends the day-before (within 24 h) and 2-hours-before; a booking made inside those windows skips them. No route or template: the message is logged as failed, booking still works | i15 Done-when | Low |
| 15 | No-show job at 00:10 IST marks yesterday's still-booked appointments no-show. Checked-in or with-doctor ones left at the end of the day stay as they are | Safe default | Low |
| 15 | Calendar shows 09:00–18:00 plus any hour with a booking; the demo's "Lunch" row isn't shown (each doctor's hours differ). Teleconsult visit type not offered (no video yet) | Demo differs | Low |
| 13b | Health card QR = `/card#<card details>~<token>`: details stay in the fragment (never sent to a server); the token is the patient id sealed for this hospital, so a scan opens the record only for signed-in staff of this hospital. Anyone with the link sees the card (demo: "anyone with it sees this card") | Doc i13 | Low |
| 13b | The card shows no hospital phone or logo yet ("if found, call <hospital name>"): the profile/logo come from settings later | Small | Low |
| 13b | Patient files: PDF, PNG or JPEG up to 10 MB, counted in storage; Remove only hides a file (kept, may be part of the record). No demo screen for the Files tab: built from the kit | Records are kept | Low |
| 13b | Added `qrcode-generator` 1.4.4 (the demo's QR library) | Same QR as the demo | Low |
| 13a | Step 13 split: 13a = registry, register, search, profile (Overview), consent; 13b = health card + QR + print, patient files | Size | Low |
| 13a | Aadhaar keeps only its last 4 digits (Aadhaar Act s.29: no full number without an Aadhaar vault). ABHA, voter ID and passport are sealed with the app key and shown masked. One ID proof per patient, as the demo form | Doc i13 "masked" | Low |
| 13a | MRN = hospital address up to its first dash, in capitals, + 6 digits (SUN-000001); one counter per hospital, gap-free even under parallel registration (tested) | Demo MRN shape | Low |
| 13a | Consent to the privacy notice is always needed to register; no hospital setting yet. Registering an unconscious emergency patient without consent comes with Emergency (21) | DPDP; Doc i13 said "(setting)" | Low |
| 13a | Same mobile + name + birth date is refused unless "Register anyway"; same mobile alone only warns | Families share phones | Low |
| 13a | Full phone numbers (patient and next of kin) only for people with patient:update; others see the last 4 digits. Every record open writes `patient.viewed`; audit details never hold patient data (tested) | Demo masks phones | Low |
| 13a | Patients list: "Last visit" and "Doctor" columns become "Registered" until appointments (15); Since 15 the patient record has "Book appointment"; the list columns and a "book" choice after registering still wait (need a last-visit read from appointments). Payers are the demo's list until the insurance step | Not built yet | Low |
| 13a | Search (user's choice 2026-12-14, option 1): terms table `patient_search_terms` (name words, mobile 10 digits and last 4, MRN), matched by prefix with only `>=`/`<`, because under row security `LIKE` and `||` can't use an index. Searches need 2+ characters; no substring match inside a word. Few matches: candidates first; many: walk newest patients. 7–23 ms at 200k | Doc i13 Done-when | Low |
| 13a | The search speed test (200k patients) adds about 2 min to `make check`; its rows are deleted after | Done-when needs proof | Low |
| 21a | Wards and beds are set up on their own page (Wards & beds, new permission `ward:manage`, module ipd); the demo only says "in Settings" and has no screen. The board needs `bed:manage` | Nurses run the board; setting up wards is an admin job | Low |
| 21a | A ward's bed-day price is a row of the price list (Settings › Service prices), optional until admissions (21) need it; per-branch prices apply | Bills (17) copy price and tax from the price list (12b) | Low |
| 21a | Bed statuses: available, occupied, cleaning, blocked (Doc i21). The demo's "Discharge due" and "Reserved" wait for admissions (21). Occupied is set only by an admission; blocked needs a reason | Doc i21 | Low |
| 21a | Beds are added in batches (prefix + numbers, up to 100); a code is unique per branch; a batch with any taken code adds nothing. Beds and wards are taken out of use, never deleted | Keeps history for admissions | Low |
| 21a | The console still shows IPD as "planned": admissions, transfers and discharge (21) aren't built | Only wards and beds exist | Low |
| 21a | Fixed a flaky 04d/04c test: a random test name could be six digits and was read as the code | Test bug, not product | Low |
| 14 | Clinical details (specialty, reg. no., fees, room) are added on the Doctors page, not in the Add employee wizard as in the demo; "Add doctor" opens Staff & Users | Staff is core, Doctors is a plan module; keeps the two apart | Low |
| 14 | Registration no. 4–30 of A–Z 0–9 / . -, stored in capitals without spaces, unique per hospital. Specialty from a fixed list of 23 | Duplicates are almost always typing mistakes | Low |
| 14 | Fee and follow-up fee 0–₹1,00,000 in paise; follow-up within 0–90 days and never dearer than the fee. Bills (17) read the fee from here | Doc i14 | Low |
| 14 | Weekly hours per branch, several sessions a day; slot 5/10/15/20/30/45/60 min; max patients per session optional. A doctor's sessions may never overlap, at any branch. Not limited to the branch's OPD hours | Done when; night/emergency doctors | Low |
| 14 | Leave = whole days at every branch, up to a year ahead; overlapping leave refused; past leave can't be removed. A one-day change (off or other hours) is per branch and date | Simple and testable; half-day leave = a one-day change | Low |
| 14 | Leave is set by schedule:manage at the doctor's home branch; hours by schedule:manage at that branch. A doctor is seen from the home branch and from any branch they work at, so a doctor's first hours at another branch are set by someone who sees them (admin or an every-branch planner) | Doc 05 §3.3 branch rule | Low |
| 14 | Slots use India time (fixed since 06); slots already started today are left out. Bookings are subtracted in step 15. Teleconsult flag (demo) waits for the tele module | No appointments yet | Low |
| 14 | The demo's "Duty" (In OPD / In surgery) is replaced by today's status from the schedule (working hours, leave, holiday, off); "Last sign-in" column dropped | No live duty data exists | Low |
| 14 | Setup checklist step "Doctors & schedules" (required) ticks once a doctor has weekly hours; shown only while the module is on | Demo platform-ops-data rule | Low |
| 12b | Department form has no "Services offered" text: services are price-list rows with a department | Free text names had no price, and bills need one | Low |
| 12c | KYC kinds: PAN, GST certificate (only with a GSTIN), registration certificate, cancelled cheque/bank letter; "sent" ticks the checklist, review blocks nothing | G30 | Low |
| 12c | Bank change and KYC upload refused in a support session; bank change needs the password again (5 min) | Money destination | Low |
| 12c | Console review uses new perm `kyc:verify` (Owner, Finance) and a "KYC & bank" tab (no demo screen; built from the kit) | Doc 08 has no row for it | Low |
| 12c | Contact's state must match the GSTIN's state code; change GSTIN first | Platform invoices pick IGST vs CGST+SGST from it | Low |
| 12b | A department belongs to one branch (as in step 03); a CSV department name in two branches is refused for that row | Keeps the existing table | Low |
| 12a | Idle sign-out range 5–30 min, not 5–60 | Never longer than the platform's own 30 | Low |
| 12a | Single active session shown as always on, not a switch | Sessions already end the old one (step 04a) | Low |
| 12a | Tax defaults (GST 2.0, 22 Sep 2025): consultation & lab exempt; room > ₹5,000/day non-ICU 5%; medicines 5%; cosmetic 18%. The tax step ticks only once the admin saves | Admin must check with their accountant; bills (17) copy the rate | Low |
| 12a | Saving security doesn't ask for the password again yet | Hospital re-auth is built in 12c (bank change); then add `.Again()` | Low |
| 02a | G3: paths are `/api/v1/platform/*`, `/api/v1/app/*`; cookie paths match | Doc 11 proposal | Low |
| 02a | G8: the platform has its own email sender, set by env vars; Mailpit locally | Doc 11 proposal | Low |
| 02a | G9: envelope encryption, AES-GCM, master key from env, `key_id` stored | Doc 11 proposal | Low now, high after real data |
| 02a | G17: separate insert-only audit logs with a hash chain. Retention (7 y / 3 y) not enforced yet | Doc 11 proposal | Low now, high after real data |
| 02a | A locked account gets the same "incorrect" answer as a wrong password; the person is told by email | Otherwise strangers can find out which accounts exist | Low |
| 02a | "Locked" isn't a stored status: `locked_until` decides. Locking doesn't end a session that is already open, unless the wrong tries came from inside it | Otherwise a stranger could sign an Owner out | Low |
| 02a | Common-password list is a local file (46k entries) | No outside service sees anything | Low |
| 02a | `reset-mfa` also clears the password and sends a new setup link | Knowing the password alone must not be enough to enrol a new phone | Low |
| 02b | The console menu shows only pages that exist; each step adds its own. Demo's search box and bell wait for 03 and 10 | No dead links | Low |
| 02b | The name button at the top shows your account and Sign out, instead of the demo's role switcher | `frontend/CLAUDE.md` says not to copy the switcher | Low |
| 02b | Sign-in asks for "Email" (demo: "Username or email"), and has no "Hospital sign-in" link | The API takes email only; each hospital has its own address | Low |
| 02b | Multi-step progress, command palette and first-run tour not built yet, though Doc 12 §1 lists them for 02 | Nothing in the console uses them; build in 06 and 12 | Low |
| 03 | G2: the hospital comes from the `Origin` header. Locally Vite adds it to reads, which browsers send without one | Doc 11 proposal | Low |
| 03 | G4: hospital status is provisioning → setup → live ⇄ inactive → deleted. Reactivating returns to live, or to setup if it never went live | Doc 11 proposal | Low |
| 03 | G18: the subdomain can change only before go-live; 3–30 characters | Doc 11 proposal | Low |
| 03 | An unknown hospital's page may read the API's "not found" answer (Doc 10 §2.3: no CORS at all) | Otherwise the browser hides the reason and the page says "can't reach the server" | Low |
| 03 | Two database sign-ins: `hms_app` (hospitals, isolation always on) and `hms_admin` (console) | Step 03 file; a flaw in a hospital page can't reach console tables | Low |
| 03 | The hospital list leaves out what doesn't exist yet: plan, users, renewal, persona, CSV, details page. "Notify Tenant Admin" waits until a Tenant Admin exists | No dead buttons | Low |
| 05 | Pro includes POS, purchase and the H1 register; Enterprise includes everything offered | Doc 08 §2.1, where the demo differs. Editable in the console | Low |
| 05 | Doc 08's three inventory modules (items & stock, purchase, department use) replace the demo's medicine master and stock | Doc 08 is newer | Low |
| 05 | A new hospital has no plan, so only the core works until an Owner chooses one; the wizard (06) will ask | Nothing is given away by accident | Low |
| 05 | Changing a hospital's plan needs password + code. Since 08c it applies at once only in a trial or before anything is paid | No invoices yet | Low |
| 05 | The Owner and Developer have the kill switch. A Developer sees modules and hospital names, not prices | Doc 14 §2 | Low |
| 05 | G12: branches and logins are refused at the limit. Storage is measured in 10a | Doc 11 proposal | Low |
| 05 | A module serves at most 10 requests at a time; others wait 2 seconds | Doc 14 rule 7 | Low |
| 04a | Codes go by email until SMS and WhatsApp exist (07) | Nothing else can send yet | Low |
| 04a | The security question alone is enough as a second check, as in the demo. It is the weakest of the three | Follows the demo (G25) | Low |
| 04a | The phone page shows the IP address, not a place name | A place needs an outside lookup service | Low |
| 04a | "This wasn't me" ends that sign-in attempt and emails the hospital's admins | Doc 11 G7 | Low |
| 04a | Sign-in is limited to 100 tries per 15 minutes per IP address and hospital; an account locks after 5 wrong tries | A whole hospital often shares one address | Low |
| 04a | 30 min idle, 12 h at most, device trusted 30 days. Fixed until settings (12) | G7, G31 | Low |
| 04a | Second-check attempts live in Redis, not in a `login_challenges` table | They last 15 minutes; a lost one only means signing in again | Low |
| 04a | Each hospital has its own cookie names | Cookies on neighbouring subdomains can't mix | Low |
| 04a | The first admin needs no plan; later ones count against the plan's login limit | A hospital must be able to start | Low |
| 04a | Admins are invited from All Tenants → Hospital admins; the demo does it in the wizard (06). No "Forgot password" link until 09 | Wizard isn't built | Low |
| 06 | Files on Amazon S3, Mumbai (`ap-south-1`), as asked. Locally RustFS stands in: MinIO's images can no longer be downloaded | User's choice; MinIO pulls are refused | Low |
| 06 | Pictures are PNG or JPEG only (SVG can carry scripts); logo 1 MB, browser icon 256 KB, login background 2 MB, at most 4000 px a side; the server decodes each one fully | Safety | Low |
| 06 | Pictures are private; pages get signed links valid 1 h, reused for 30 min so a page that refreshes every 10 s doesn't reload them | Doc 11 G15 | Low |
| 06 | The wizard replaces quick-add and needs password + code (it chooses a plan and invites an admin). Category is Hospital only; the others are shown, not on sale | Clinic and shop come later | Low |
| 06 | Provisioning seeds the first branch, 14 departments and the Hospital Admin role only. Other system roles wait for 04b; tax rules for 17a (G35) | Their tables don't exist yet | Low |
| 06 | Trial (0/7/14/30 days) and billing cycle are stored; nothing acts on them until 08a. Time zone is fixed to India | G13 | Low |
| 06 | The admin's phone is stored; the invite goes by email until 07 | Nothing else sends yet | Low |
| 06 | The admin's contact, held for the run, is erased once it finishes | No personal data kept longer than needed | Low |
| 06 | Hospital page has Overview, Users, Modules, Theme, Security, Activity, Notes. Setup (25/26), Billing (08), reset and persona (09), export and delete (G16) wait for their steps; Danger zone = deactivate | No dead buttons | Low |
| 06 | Notes: Owner, Finance, Support may write (new permission `note:write`); every console role reads | Doc 10 roles | Low |
| 06 | No self sign-up; only the platform adds hospitals (G13) | Doc 11 proposal | Low |
| 07 | Channels are a tab of the hospital's page, not a wizard step | The wizard would have to hold secrets in the browser before the hospital exists | Low |
| 07 | v1 providers: SMTP, MSG91, Meta WhatsApp. Each hospital uses its own accounts (BYO, Doc 07 §7); platform-shared senders and message credits wait (G29) | Doc 07 default | Low |
| 07 | G26: the platform's Owner and Support edit channels (`channels:manage`); the Tenant Admin only sees their state (API now, screen with Settings in 12) | i07 says read-only in v1 | Low |
| 07 | Saving keys asks for password + code; a blank key keeps the saved one | Secrets | Low |
| 07 | 4 tries per channel (first + 3 retries), then the fallback gets 4. A missing or unapproved template skips the retries and goes to the fallback | Done when | Low |
| 07 | A hospital's SMTP server may not be on a private or internal address (except locally) | Stops a hospital's settings from reaching our Redis or the cloud's metadata | Low |
| 07 | The message log keeps a masked address; the full address and the details are erased once sent or given up | DPDP | Low |
| 07 | Marketing needs `Consent: true`; nobody has it until patients (13). Marketing can't share the OTP sender | Doc 07 §1, §6 | Low |
| 04b | Moved here from 04a: staff, the permission tables, roles, branch switcher, staff password reset | 04a is the Tenant Admin only | Low |
| 04b | Nobody can assign a role holding permissions they lack. So in practice only the Admin assigns most roles | Approved fix against self-promotion | Low |
| 04b | The permission catalogue lives in code (`internal/rbac`), not in a `permissions` table; roles store permission keys. All planned modules' permissions are listed now, as the demo's picker shows them | One source; a key no route uses does nothing | Low |
| 04b | Permissions are read from the database on every request (one query), no Redis cache | A role change takes effect at once; cache later if it shows up in timings | Low |
| 04b | Login links go by email only; WhatsApp/SMS sending of login details waits for approved templates (07) | Demo shows all three | Low |
| 04b | Mobile number required for every employee (demo); email optional | Demo; 04c sends reset OTPs there | Low |
| 04b | Employee IDs `EMP-0001`, one series per hospital | Demo | Low |
| 04b | Staff list and staff actions follow the current branch: a person with staff rights at Branch A sees and manages Branch A's staff only, unless they hold them at every branch | Doc 05 §3.3 | Low |
| 04b | Terms acceptance stays for admins only | It is the hospital's contract with HMS | Low |
| 04c | "Forgot password" asks Staff / Admin first. On each path the other kind, unknown names and people who can't reset look the same (a stand-in in Redis walks the staff steps); where the code went isn't shown on the staff path | Doc 09's no-account-discovery rule | Low |
| 04c | Staff code: the hospital's OTP channel (template `password_reset`: {{name}}, {{code}}, {{hospital}}) to phone and email, else HMS's email, else nowhere (page looks the same; admin gives a slip) | Doc 07 BYO channels | Low |
| 04d | One owner per hospital (an admin); transfer needs the password again and a code to each of the two people; no security PIN (re-auth does that job) | User's choice, 2026-12-13 | Low |
| 04c | Staff reset their own password by OTP (Doc 06 §2, G7), not admin-only as the demo's wizard says | User's choice, 2026-12-13 | Low |
| 04b | Every employee is a `users` row; status `none` = no login. No separate `staff` table | One name/email/phone, no copies to keep in step | Medium |
| 04b | No email is stored as `''` (unique only when set) | Keeps every older caller unchanged | Low |
| 04b | A slip's first sign-in skips the second check; setting their own password then signs admins (and staff, if the hospital asks for the check) out, so the next sign-in passes it | They have no security question yet | Low |
| 04b | Someone without an email can't get codes by email: the security question is their only second check | Nothing else to send to until SMS (07) | Low |
| 04b | Only logins (invited or active) count towards the plan's user limit | Ward staff without login aren't users | Low |
| 08a | Seller details (legal name, GSTIN, state, address, prefix) are entered in console Settings → Invoicing by an Owner, with password + code. No invoice is issued before | User's choice, 2026-12-12 | Low |
| 08a | GST 18%: CGST + SGST 9% each when the hospital's state code equals the seller GSTIN's, else IGST. The hospital's GSTIN decides its state when it has one. Tax on the total, to the paisa; the total rounds to the rupee with a "Round off" line | G11 defaults; the accountant still checks (G35) | Low |
| 08a | Invoice numbers `PREFIX/26-27/00042`, one series per prefix and financial year (April), no gaps | G11 proposal | Low |
| 08a | SAC 998314 on every line, as in Doc 08 §7 | Doc 08; ask the accountant if SaaS should be 998315 or 997331 | Low |
| 08a | States: trial/active → due when the invoice goes out (15 days ahead) → grace at the renewal date → expired 7 days later. Archive: Owner, 90 days after the end | Doc 08 §6; "due" here means "invoice out" | Low |
| 08a | No trial: invoiced at once and in grace straight away, so 7 days to pay | Nothing is given free by accident | Low |
| 08a | A plan chosen in the console (not the wizard) bills yearly | No cycle is asked there | Low |
| 08a | Custom-price plans (Enterprise) get no automatic invoice; the Billing tab says why | Nothing to price them by yet | Low |
| 08a | The invoice has the plan line only; billed extra modules have no price yet, so add-on lines wait for the add-ons price list | G11 "add-on lines": no prices exist | Low |
| 08a | Reminders 15/7/3/1 days, grace, ended, 90-day final: from HMS's own mailer to the hospital's admins, once each. A day the run missed isn't sent late. Daily run 09:00 IST | G23, G8 | Low |
| 08a | PDF: A4, core font (Rs. not ₹), made on first download and kept; an issued invoice and its PDF never change (database trigger) | No Chrome on the server | Low |
| 08a | Staff can't open the Subscription page; when it has ended they see the first admin's name and phone | Doc 08 §6 | Low |
| 08a | Usage card shows logins and branches; patients, storage and messages wait for 13, 10a, credits | No numbers for them yet | Low |
| 08b | G14: maker–checker is on unless an Owner switches it off (Settings, password + code); it works only with 2+ active Owner/Finance members, else the Payments page warns. Above ₹50,000 *received* | Doc 11 proposal | Low |
| 08b | While maker–checker works, Finance may also ask to switch a subscription on without payment; another member approves. Without it, Owner only (as 08a) | Doc 08 "second approval"; STATUS note from 08a | Low |
| 08b | The approver must differ from the verifier and, for console-recorded payments, from the recorder | Doc 08 §7 | Low |
| 08b | Hospital UTR 10–22 letters/digits; console record (cheques) 6–22. Spaces removed, capitals. Same UTR twice in one hospital = refused (double submit) unless rejected; across hospitals = flagged | Demo; Doc 08 | Low |
| 08b | Paid on / credited on: within the last year, not in the future. Amount ≤ ₹1 crore | Typing mistakes | Low |
| 08b | Proof is optional; PNG, JPEG or PDF by content, 5 MB, attached once while pending | G15 | Low |
| 08b | A hospital's payment method follows the account (bank transfer or UPI); the console picks NEFT/IMPS/RTGS/UPI/cheque | Demo | Low |
| 08b | Receipts: own gap-free series `PREFIX/RC/26-27/00001`, for full and part payments; PDF on first download. The email links to the Subscription page (the mailer has no attachments) | GST rule 46 style; mailer limits | Low |
| 08b | Overpayment → credit ledger; the next invoice takes it automatically as a "credit" payment | Doc 08 §7 | Low |
| 08b | Receiving accounts: details sealed with the master key, bound to the account's ID; no editing (add a new one, switch the old off). The console shows ••••last 4; the hospital's pay screen shows the full number | Doc 08 §7.1 | Low |
| 08b | Payments and accounts pages: Owner and Finance only (`account:view`), not Support/Viewer: proofs can hold bank details | Doc 08 §3.1 roles | Low |
| 08b | Finance is emailed when a hospital sends a payment | So the 1-working-day promise is kept | Low |
| 08c | Upgrade = dearer plan, same cycle, while active: an invoice for (new − old) × days left ÷ days in the period, to the paisa; applied only when that invoice is fully paid; the renewal date stays | i08 note; G11 | Low |
| 08c | Downgrade, equal price or a cycle switch: at the next renewal. The renewal invoice is priced by the new plan; the change applies when it is paid | Doc 08 §6 | Low |
| 08c | Trial, or a subscription that started without a trial and has paid nothing yet: any change applies at once | Nothing to prorate | Low |
| 08c | No change while the renewal invoice is out (due, grace, expired): "pay it first" | An issued invoice can't be edited and credit notes wait for G35 | Low |
| 08c | Custom-price plans (Enterprise): the console moves a hospital to or from them at once; the hospital's card says "Ask HMS" | No price to invoice | Low |
| 08c | Usage check (branches, staff logins) on request and again when the renewal invoice goes out; if it no longer fits, the change is cancelled and the admins emailed | Doc 08 §6 "after a usage check" | Low |
| 08c | One waiting change at a time. It can be cancelled until an invoice is tied to it | GST invoices are final | Low |
| 08c | Upgrade invoice due in 7 days (sooner if the renewal is sooner). Unpaid when the renewal invoice goes out: the renewal is priced by the new plan, and paying either applies it | Keeps plan and price together | Low |
| 08c | Hospital admins change plans without password + code (like sending a payment); the console still asks | Same as 08b | Low |
| 09 | G1, G10 as proposed: persona 30 min, read-only unless "Allow changes" is ticked, reason required; one-time 60 s code → `/persona#code` → session cookie | Doc 11 proposals | Low |
| 09 | Approving a reset asks password + code (demo: a tick only); the "I called the owner" tick is required too. Rejecting needs a reason | Most powerful account in a hospital | Low |
| 09 | A reset request waits 24 h for approval. Its code goes to the email on file only, via the platform mailer; WhatsApp waits for platform channels (G8) | Doc 06 "registered contact only" | Low |
| 09 | Unknown emails, staff and invited people get the same "sent to support" answer and the same backoff; nothing reaches the console. Staff self-service reset waits for 04b | No account discovery | Low |
| 09 | A new request replaces the waiting one. The window works only in the browser holding the reset cookie | Doc 06 §2 refinements | Low |
| 09 | After a reset: every session ends, every trusted device is forgotten (the next sign-in asks the second check), the user and other admins are emailed (no "backup contact" field exists) | Doc 06 "notify backup contact" | Low |
| 09 | "Not a recent password" = not the current one; no password history kept | No history table yet | Low |
| 09 | Consent is per user, chosen by the user: 24 h, 7 days, or until turned off. Turning it off ends any session at once. The Tenant Admin granting it for staff waits for 04b | Doc 06 §1; no staff yet | Low |
| 09 | A support session can never accept terms, change consent, forget a device or pass a password check, even with changes allowed. One session per user: a new one ends the old | Realm can't be escalated | Low |
| 09 | With changes allowed, each change is marked in the hospital's log (`supportBy`); the platform log has start, open and end, not each change | Doc 06 "both logs" | Low |
| 09 | The console shows an "Open hospital" link for 60 s after starting, instead of opening the tab itself | Browsers block tabs opened after a network call | Low |
| 11 | System Check runs from a 1-minute tick (no 30 s checks); Run now runs in the API, so the page needs no polling | Simple, works with the worker down | Low |
| 11 | Audit chain check reads last night's full verify; slow queries = running > 2 s right now; clock = app vs database | 10 s limit per check; no pg_stat_statements; no outside calls | Low |
| 11 | New `health:view` (Owner, Support, Viewer, Developer): summary only. Redis `maxmemory 256mb noeviction` locally; DB budget 20 GB (`DB_BUDGET_BYTES`) | Doc 13; 8 GB VPS | Low |
| 26a | Releases come from each API/worker start (no CI yet); "previous" = the release before the live one. Staging, gates, rollback wait for step 26 | No pipeline until step 18 | Low |
| 11 | Alerts only on "fail"; critical ones email Owners and Developers once per alert. A hospital's own problems are warnings, never alerts | Avoid alert noise | Low |
| 11 | Hospitals tab: live hospitals only; "no second check" = admin without a security question; setup age left out until 26a | Emailed code always exists; no setup-flow data | Low |
| 11 | Backup checks show "not set up" until step 18; external uptime pinger moves to step 18 | Needs the backup job and an outside service | Low |
| 11 | Bell = open alerts + reset requests, from the cached dashboard answer (no polling) | Demo; idle timeout | Low |
| 11 | Flaky web tests under load (`system.test.tsx` "Run all checks now…", `team.test.tsx` first test) failed `make check` once on 2026-12-13; their waits are now 5 s. Passed 4 runs in a row after | Flaky timing | Fixed |
| 10 | Dashboard: cached 60 s for everyone; payment and approval items only for `account:view`, reset items only for `reset:approve`. The page doesn't poll | Doc i10; idle timeout | Low |
| 10 | Dashboard "stuck in setup" = not live yet (provisioning or setup); no day count until setup flows (26a) | No setup-flow data yet | Low |
| 10 | Access Requests and the Channels tab no longer refresh every 5–10 s (refresh on tab focus): polling kept idle console sessions alive | Idle sign-out must work | Low |
| 10 | Developer also reads the console (tenants, plans, subscriptions, channels; no actions): the demo gives Developer `view`. Five role tests updated to match | G5 + demo `P_PERMS` | Low |
| 10 | Reset 2-step sends the member back to "invited": password and authenticator are both set again | Whoever has the phone may know the password | Low |
| 10 | Role change and disable sign the member out everywhere; enable restores "active" only if they had finished setting up | Safe default | Low |
| 10 | Audit CSV: up to 50 000 rows a file, the current filters; console export Owner only + reauth; the export is logged | Doc 10 "export audited" | Low |
| 10 | Hospital audit page: Tenant Admin only; HMS team members show as "HMS team"; a support session can read but not export | DPDP, Doc 06 | Low |
| 10 | Audit cells starting with = + - @ are prefixed with ' in CSV | Spreadsheet formula injection | Low |
| 10a | Storage limit blocks only new hospital uploads (none exist yet; `usage.Room`). Payment proofs, invoices, receipts and console theme files are never blocked, but count | A full hospital must still be able to pay | Low |
| 10a | Storage shows exact file bytes, live; the database estimate is nightly and not counted against the plan | Doc 14 §5 | Low |
| 10a | A feature "action" = one request that passes `modules.Gate`, GET included; core routes outside a module aren't counted | Simplest honest count | Low |
| 10a | `usage` may use `AsPlatform` (like `subscription`): it reads every hospital for the nightly run and the console | Platform metering | Low |
| 10a | Every console role can read the Usage tab (counts only) | Doc 08 viewer sees tenants | Low |
| 09 | Consent requests ("Ask for consent") go by email, at most once an hour per person | Demo | Low |

## Your manual tests, not done yet
| Step | Test |
|---|---|
| 24c | 1. First sign-in after the update: the tour starts; end it, reload: it stays away. Name at the top → Take the tour. Try it on a phone too |
| 24c | 2. Two browsers: an employee applies for leave; HR's bell counts up without a reload. Click it, approve; the employee's bell rings |
| 24c | 3. Press Ctrl K, type "Rahul", Enter: the patient opens. Type "bill", a colleague's name; as a basic employee no patients are found |
| 24c | 4. Helper (bottom right): "how do I add a doctor?" → Open Staff & Users. Ask something your role can't do |
| 24c | 5. Language button: Hindi, then Bengali, on the sign-in page and inside. Sign in on another computer: the language follows. **Let a native speaker read both** |
| 24c | 6. Name → Media storage → Google Drive, paste a folder link, save; the menu now opens that folder. A wrong link is refused |
| 24a | 1. Sign in as each role (doctor, receptionist, accountant, HR, nurse, lab, basic employee): each sees a different home at `/` |
| 24a | 2. Receptionist: search a name, check a patient in; the doctor's home shows them as next without a reload. Doctor: Call in, then Continue consultation |
| 24a | 3. Accountant: Collected and Outstanding match Billing; hover the chart, switch it to a table; collect a due; close the day |
| 24a | 4. On a phone and in dark mode: tiles, chart, lists. Switch a module off in the console: its tiles go |
| 24b | 1. `make migrate-up`, restart API and worker. Accountant: menu › Analytics: switch the four periods; Revenue, Collected and dues match Billing and the pharmacy's sales |
| 24b | 2. Download CSV (open in Excel) and PDF (check the print); Settings › Audit shows both downloads |
| 23 | 1. `make migrate-up`, restart API. Console: Patient portal module on for Sun. Give Rahul the phone 9876543210, plus a released CBC, an unpaid bill and the Test gateway (17c) |
| 23 | 2. `http://sun.<local domain>/portal`: enter 9876543210. Open Mailpit (port 8025): the code is there. Type it: "Hello, Rahul". A wrong code says so; an unknown number looks the same but sends nothing |
| 23 | 3. Lab Reports: CBC is listed; View, then Download opens the print window. An order not released shows "In progress" |
| 23 | 4. Bills & Payments: Pay → test checkout → pay by UPI → back → Refresh: paid, and staff see the receipt |
| 23 | 5. My Appointments: book, reschedule and cancel. The booking shows in the staff's Appointments |
| 23 | 6. Home › Add a family member: the mother's MRN. Reception › Portal Requests: check and Approve. Reload the portal: she is in the switcher; her records show, not his |
| 23 | 7. End the subscription in the console: the portal says view-only and has no book or pay buttons |
| 23 | 8. On a phone and in dark mode: all six pages, the health card's print, and a photographed prescription; compare with `make demo` → View as Patient |
| 22a | 1. `make migrate-up`, restart API and worker. Console › hospital › modules: Attendance, Shifts, Payroll on. Staff: Bablu (nurse, with a login, Employee role) and Neha (HR Manager). Templates for messages, if wanted: `correction_decided`, `leave_decided`, `roster_published`, `swap_asked`, `swap_decided`, `payslip_ready` |
| 22a | 2. As Bablu on a phone, My Attendance (`/me/attendance`): Check in → time shows and the button becomes Check out. As Neha, Attendance: Bablu is Present or Late. Export month downloads a CSV |
| 22a | 3. Neha: Shift Management (`/shifts`): give Bablu Night on two days next week → "changes not published"; Publish → Bablu sees them under My shifts |
| 22a | 4. Bablu: My Leave: 2 days of Casual on those days. Neha: Leave Requests shows the roster clash in amber; Approve asks once more; Bablu's balance drops by 2 |
| 22a | 5. Bablu: Request correction for yesterday. Neha: Attendance › Corrections › Approve; the day shows "Corrected" |
| 22b | 6. Admin: Salaries (`/salaries`): give Bablu a salary from this month, and tax and bank details (it asks for your password). Payroll (`/payroll`): his line shows gross, loss of pay, PF, ESI, net; others are listed as "No salary yet" |
| 22b | 7. Process → Approve → Bank file (CSV with his account) → Publish. As Bablu, My Payslips (`/me/payslips`): the slip; Print or save as PDF (A4). Back in Payroll nothing can be changed any more |
| 22b | 8. Payroll › Rates: show the numbers and `backend/internal/payroll/sample.csv` to the accountant, then fill in "Checked by". 390 px and dark mode on all nine pages, next to `make demo` › HR & Payroll and My Work |
| 21b | 1. `make migrate-up`, restart API and worker. Console › hospital › modules: "Department requests & use" on. Stock Places: one place of type Ward, **named exactly like a ward** in Wards & beds (e.g. Ward B). Roles made before today: tick the three new item permissions for Nurse, Lab Technician, Store Keeper and Pharmacy |
| 21b | 2. Department Stock (`/department`) as a nurse: Request items › Gloves, 5 boxes, Urgent › Send. As the store keeper: To issue › Issue › send only 40 → "Partly issued"; issue the other 10 → "Issued". Stock › Ledger of the store shows both transfers |
| 21b | 3. As the nurse: Our requests › Receive both; on one type 2 fewer → it asks what happened. Billing › the patient: still nothing charged |
| 21b | 4. Bed Management › click Rahul's bed › Use items: Ward B is already chosen; 2 gloves › Save → "added to the patient's charges"; the bed shows Gloves × 2; Billing › Rahul shows exactly one line for 2 gloves |
| 21b | 5. Used items › Reverse that entry with a reason: gone from Rahul's charges, stock is back. Use again, issue his bill, Reverse → refused |
| 21b | 6. Laboratory: "Use items" at the top (department use, no patient), and the box icon on a collected sample (that patient) |
| 21b | 7. Usage report: this month by department, cost and charged. Batch recall of the gloves' batch lists Rahul |
| 21b | 8. 390 px width and dark mode on `/department` and its dialogs (no demo screen; built from the kit) |
| 21 | 1. `make migrate-up`, restart API and worker. Hospital Admin › modules: IPD and Emergency on. Wards & beds: two wards with a price each (e.g. General ₹1,500, ICU ₹6,000) |
| 21 | 2. Bed Management in two browser windows: click a free bed › Admit here › pick patient, doctor, reason › the bed turns Occupied with the first name in **both** windows without reload |
| 21 | 3. Click the occupied bed: stay, bed-days, charges. Transfer to the ICU bed: old bed goes to Cleaning. Advise discharge: tile counts "Discharge advised" |
| 21 | 4. Discharge › Discharged home: refused until a summary is signed. Write and sign it, Discharge: bed to Cleaning, charges on the patient's bill (Billing › patient), one line per day per ward. Print summary (A4) |
| 21 | 5. Amend the summary with a reason: print shows "amended, version 2". Discharged in the last 7 days lists the patient |
| 21 | 6. Emergency: set on-call doctor and bays in Set up. Quick registration with no name, P2: the on-call doctor gets the alert (needs template `er_alert`). Assign bay, Re-triage, Admit (opens admit with the patient), close another as Referred (note required) |
| 21 | 7. Patients › open the "Unknown male" record › Merge into patient › choose the real one, reason, password: the real patient now has the ER visit, admission and bills; the temporary one says merged |
| 21 | 8. Phone width (390 px) and dark mode on Bed Management, Emergency; compare with `make demo` → Beds / Emergency |
| 20 | 1. `make migrate-up`, restart API. Stock Places: a place of kind Pharmacy. Staff: add a login "Main counter" with role Pharmacy account. Pharmacies (`/pharmacies`): Add pharmacy on that place with that login. A second pharmacy needs the Multi-counter module |
| 20 | 2. Receive Dolo into the pharmacy in two batches with different expiry. As a doctor, write a prescription with Dolo; Prescriptions → send icon → Send to pharmacy |
| 20 | 3. Sign in as the counter login: only Counter, Queue, Sales show its own pharmacy. Queue → Dispense: quantities from 1-0-1 × 5 days; allergy shown; Collect now → slip opens; the batch expiring first was used (Stock › Ledger). Print the slip (A5) |
| 20 | 4. Dispense another prescription with "Add to the patient's bill": Billing shows the medicine charge unbilled; Sale return of the whole line cancels it |
| 20 | 5. Counter (POS): F2 search, scan/type the barcode, Enter adds; +strip; discount needs `invoice:discount`; cash shows change; F8 hold, Held bills → Resume; F9 charge. Schedule H item asks for the doctor; H1 asks for the patient name too |
| 20 | 6. Sales & Slips: day tiles, pick a day, open a slip, Sale return part of it (refund ≤ paid). H1 register tab: the H1 sale, date range, Export CSV opens in a spreadsheet |
| 20 | 7. Pharmacies: Pause (reason, asks your password again) → the counter login sees "paused" and can't sell; Resume. Compare table |
| 20 | 8. Phone width (390 px) and dark mode on Counter, Queue, Sales, Pharmacies; compare with `make demo` → Pharmacy › Counter / Prescriptions / Sales & Slips / Administration › Pharmacies |
| 20a | 1. `make migrate-up`, restart API and worker. Menu (Inventory on): Stock, Purchase Orders, Suppliers, Stock Places. Stock Places: add "Central store" and "Pharmacy" (Main branch), a "Ward" at another branch; approval limits show ₹50,000 / ₹2,000 |
| 20a | 2. Suppliers: add one (bad GSTIN refused). Stock › Receive stock: supplier, invoice no., Dolo 650 batch + expiry month + cost/MRP per strip → Post GRN. Same invoice again → "already entered". Items tab shows strips + tablets; ledger shows "Purchase (GRN)" |
| 20a | 3. Opening stock (needs Adjust): GRN kind "Opening stock", no supplier/GST. Non-tracked item (gloves): batch and expiry boxes are disabled |
| 20a | 4. Transfer 10 to Pharmacy → Transfers tab "In transit"; switch place to Pharmacy, Receive 8 → note required → "2 didn't arrive". Both ledgers show the rows |
| 20a | 5. Adjust −1 "Damaged" (under ₹2,000) → posted. Adjust above the limit → Adjustments tab "Waiting for approval"; you can't approve your own; another user approves → posted. Reject needs a reason |
| 20a | 6. Stock count tab: type counts, Post count → one row per difference. Expiry tab: batches by band (expired / 30 / 90 days); Return to supplier on a batch → debit note; the supplier's due drops. Write off a batch with a disposal note |
| 20a | 7. Reorder: set a reorder level, Reorder tab → Draft purchase order (prefilled) → Save draft → Send for approval (above ₹50,000 waits for another user) → Receive against the PO; status Partly received/Received |
| 20a | 8. Suppliers › Pay more than due → refused; pay part → due drops. Batch recall: type a batch no. → places and (after 20/21b) patients. Mobile 390 px and dark mode on all four pages. Next morning System Check › hospitals shows no stock warning |
| 19c | 1. `make migrate-up`, restart API. Console: the hospital's plan must include Radiology (Hospital Pro) or turn it on. Settings › Service prices: add "X-Ray Chest PA". Templates `rad_critical`, `rad_report` (Alerts/Reports routed) |
| 19c | 2. Staff: give someone the Radiographer role and someone the Radiologist role. Menu: Radiology. Modality tiles X-Ray/CT/MRI/USG; filter All/X-Ray/… |
| 19c | 3. Doctor in a consultation: Order imaging → X-Ray, "Chest PA", Billed as, slot → listed under "Imaging of this visit"; Billing shows the charge |
| 19c | 4. Radiographer: Start scan → upload 2 photos from the phone camera → Scan done. Click an image: it opens in a new tab |
| 19c | 5. Radiologist: Write report, tick Critical → toast "Dr … is alerted now"; the red card appears; doctor Acknowledges. View → A4 print, Copy patient link; open it signed out: report text, no images |
| 19c | 6. Add addendum without a reason → refused; with one → print says "Amended report (version 2)". Front desk: cancel a scheduled study with a reason; a scanning one has no cancel. Mobile 390 px and dark mode |
| 19b | 1. `make migrate-up`, restart API. Console › hospital › Channels: route Alerts and Reports to a channel; add templates `lab_critical` and `lab_report` (fields in DEFERRED 19b) |
| 19b | 2. Register a patient with a date of birth, male 40. Order CBC; collect; Start processing; Enter results: type Hb 5.9 → "Critical low" shows as you type; submit → toast says the doctor is alerted; Console › Messages shows `lab_critical` |
| 19b | 3. As the doctor: Lab page shows the red "Critical results" card → Acknowledge → it goes. Enter again with 12 → "Low" |
| 19b | 4. As a Lab Technician: no "Verify & release". As Pathologist: Verify & release → status Released; View report: A4 print on the letterhead, Copy patient link |
| 19b | 5. Open the copied link in a private window (no sign-in): the report shows; change one letter of the link: "Report not available". Tests not verified never appear |
| 19b | 6. Pathologist: Correct (pencil) → change a value, a reason is required → report says "Corrected report (version 3)"; the history in the results dialog lists all versions |
| 19b | 7. Patient record › Lab tab lists the tests; released ones open the report. Mobile 390 px and dark mode: results dialog, report, public page |
| 19a | 1. `make migrate-up`, restart API. Console › hospital: Laboratory module on. Settings › Service prices: add "CBC" (LCBC, ₹350) and "Urine routine" (LURN, ₹150) |
| 19a | 2. http://<slug>.localhost:5173/lab/tests: Add test CBC (blood, billed as LCBC), line Haemoglobin g/dL with ranges Male ≥18y 13–17, Female ≥18y 12–15. Try low 18 / high 17: refused on the field |
| 19a | 3. Download template → add a urine test in Excel → Import. Change one low to "abc" and import: nothing imported, "Row N, low" listed |
| 19a | 4. As the doctor in an open consultation: Order lab test → tick CBC + urine, Urgent → the "Lab tests of this visit" card lists both; Billing shows two unbilled lab lines |
| 19a | 5. http://<slug>.localhost:5173/lab as a Lab Technician: urgent first. Collect sample on CBC → label dialog with barcode; Print → 50 × 25 mm page. Scan the printed barcode with any phone scanner app: reads S00000001 |
| 19a | 6. Start processing on CBC. Cancel the urine with a reason: its bill line shows cancelled. A receptionist can order and cancel but not collect; a lab tech can't order |
| 19a | 7. Lab desk: New lab order → find a patient, "Asked by" an outside doctor → order. Mobile 390 px and dark mode: worklist, test editor, label dialog |
| 16a | 1. `make migrate-up`, restart API. Console › hospital: Consultations (EMR) module on. Give a doctor a login (Staff) with the Doctor role. Menu: Consultations |
| 16a | 2. Book a patient for that doctor today, check in, Call in. The queue card shows "Open EMR" for that doctor only |
| 16a | 3. Open EMR › Start consultation. Type BP 150/95 (amber note), pulse, temp; notes; search "hyper" → I10. Save draft, reload the page: all kept |
| 16a | 4. Sign & complete without a diagnosis: "Add a diagnosis first". With one: confirm; badge "Signed · v1"; fields locked; the queue card moves to Done |
| 16a | 5. Add addendum: version history shows v1 and v2. Open as another doctor: read-only, no buttons. A receptionist: no Consultations menu |
| 16a | 6. Audit log: "encounter.viewed" for each open, with no clinical words. Phone width and dark mode; compare with `make demo` → Consultations |
| 15a | 1. `make migrate-up`, restart API. Console › hospital: Pharmacy & stock › "Items, stock & expiry" on. Menu: Item List shows; Settings checklist has "Item list" |
| 15a | 2. Item List › Add item: Dolo 650, code dolo650 (turns DOLO650), Medicine, Schedule H, HSN 30049099, GST 5%, base unit tablet, pack strip = 15. Saved: row shows Sch H, 5%, "1 strip = 15 tablet" |
| 15a | 3. Add another item with the same code: "Another item has this code" under Code. Gloves as Consumable: no schedule field |
| 15a | 4. Download CSV, add 200 rows in Excel, save as CSV UTF-8, Upload CSV: toast "N added, M updated". Break one HSN and one code: nothing changes, each problem listed by row |
| 15a | 5. Search "paracet" (generic), a maker, a code; filters Prescription only, OTC, Lab reagents, Stopped |
| 15a | 6. Stop an item (power button): it greys out under Stopped; use it again. A staff role with only "View items & stock" sees no Add/Upload/edit buttons |
| 15a | 7. Phone width and dark mode on the list and the item form. Compare with `make demo` → pharmacy › Stock (item columns only; stock comes in 20a) |
| 15 | 1. `make migrate-up`, restart API and worker. Console › hospital: Appointments module on. Menu: Appointments and OPD Queue show |
| 15 | 2. Appointments: week view, Today/‹/›, Day/Week, doctor filter. New → search a patient (2+ letters), doctor, date, a slot (taken ones crossed out), Book: toast, booking on the calendar |
| 15 | 3. Open the same week in a second browser as another clerk; book the same slot in both at once: one gets "Someone just booked this slot" |
| 15 | 4. Click a booking: details + history. Reschedule to another slot; Cancel with a reason; the slot is free again |
| 15 | 5. OPD Queue (today): Check in gives token 01; Call next moves it to With doctor; Complete. Walk-in booking checks in at once. Watch a second browser update within 2 s without reload |
| 15 | 6. TV display opens a new tab: tokens, doctor, room, no names; it updates by itself. Change one character in its link: "This display link isn't valid" |
| 15 | 7. Channels: add templates appointment_booked/appointment_reminder and route Appointment to a channel; a booking with the box ticked shows "Confirmation sent" and a row in the message log |
| 15 | 8. Patient record › Book appointment opens the booking with the patient chosen. Phone width and dark mode on all three pages |
| 13b | 1. Open a patient: the health card shows on top. Tap it: it flips to the QR side. Flip, Copy link, Open, Print all work; Print shows only the card |
| 13b | 2. Scan the QR with a phone (same Wi-Fi, use the LAN address): the card opens with no sign-in. "Open record" shows only when signed in as staff |
| 13b | 3. Change one letter in the copied link's token and open it signed in: the card still shows, no "Open record" |
| 13b | 4. Files tab: add a PDF and a photo; View opens each; Remove hides it. Audit log shows file_added, file_opened, file_removed. A 12 MB file is refused |
| 13b | 5. Account › Usage: storage used goes up after an upload |
| 13a | 1. `make migrate-up`, restart the API. Menu → Patients: 4 tiles at 0, "No patients yet" |
| 13a | 2. Register patient: click Register empty → errors under name, mobile, sex and the consent box. Fill a made-up name, mobile 98765 43210, sex, Aadhaar 2345 6789 0123, tick consent → Register: toast shows the MRN (e.g. SUN-000001), the list flashes the row |
| 13a | 3. Search the last 4 digits of the mobile, then part of the name, then the MRN: the patient is found each time; the phone shows as •••• 3210 |
| 13a | 4. Register the same name, mobile and birth date again: amber note "Already registered…" → Register anyway saves a second record |
| 13a | 5. Open the record: details show Aadhaar •••• 0123; Audit log shows "patient.viewed". Withdraw consent: the list shows "No consent", tile "Consent missing" 1. Record it again |
| 13a | 6. Edit details: change the name and save. In a second tab edit the same patient and save: "Someone else changed this record" |
| 13a | 7. A Receptionist sees full phones and can edit; a Lab Technician (patient:read only) sees •••• and no Edit button |
| 13a | 8. Phone width and dark mode on Patients and Register; compare with the demo's All Patients and Register Patient |
| 21a | 1. `make migrate-up`, restart the API. Settings › Service prices: add "ROOM-GEN · General bed-day" ₹1,500. Menu → Wards & beds → Add ward "Ward B", General, price ROOM-GEN |
| 21a | 2. Add beds → prefix B-, from 1, 12 beds → preview says B-1 to B-12 → Add. Again with from 10: refused, "already used: B-10, B-11, B-12" |
| 21a | 3. Menu → Bed Management: Ward B shows 12 free beds, "0/12 occupied · ₹1,500/day". Click B-12 → Block bed → reason "Oxygen line repair": the tile turns rose and shows the reason; Blocked count 1 |
| 21a | 4. Click B-12 → Unblock; B-3 → Send to cleaning → click again → Mark ready |
| 21a | 5. Wards & beds: take B-12 out of use (×): it leaves the board. Close Ward B: board says "No wards configured". Open it again |
| 21a | 6. Phone width and dark mode on both pages; compare the board with the demo's Bed Management |
| 14 | 1. `make migrate-up`, restart the API. As Sun's admin: Staff & Users → add "Dr. Arjun Rao", job type Doctor. Menu → Doctors: he is listed with "Add details" |
| 14 | 2. Open him → Add details → Cardiology, reg. no. WBMC-12345, fee 800 → Save. Edit hours at Main → tick Mon–Fri 10:00–14:00, 15 min → each day shows "16 slots" → Save. Doctors → Schedules shows the grid |
| 14 | 3. In his panel, Free slots on a day → next Wednesday: 10:00 … 13:45. Add leave for that Wednesday: "The doctor is on leave that day". Remove the leave: slots back |
| 14 | 4. Settings › Hours & holidays → add a holiday on next Thursday: his Thursday shows no slots (and every other doctor's at Main) |
| 14 | 5. Edit hours at North (if Sun has two branches) to 12:00–15:00 Mon: refused, "overlap the doctor's 10:00–14:00 session". 14:00–17:00 saves |
| 14 | 6. Phone width (390 px) and dark mode: Doctors table scrolls sideways; schedule dialog fits; compare with the demo's All Doctors and Schedules |
| 04d | 1. `make migrate-up`, restart the API. Account Details as Sun's first admin: Owner & security shows "Transfer ownership"; Staff & Users shows an Owner badge |
| 04d | 2. Make a second admin (with an email) and sign them in. As the second admin, try to deactivate or reset the owner: refused |
| 04d | 3. As the owner: Transfer → confirm your password → pick the second admin → both codes arrive in Mailpit → enter both: the second admin is now owner, you stay an admin |
| 04c | 1. `make migrate-up`, restart the API. Sign-in page → Forgot password → Staff → a staff username with an email: the code arrives in Mailpit; set a new password and sign in |
| 04c | 2. Same with a made-up username: the page looks the same, no mail, and every code is wrong |
| 04c | 3. Settings › Security: Password expiry 30 → save. In the DB set a staff member's `password_changed_at` 40 days back: their next sign-in asks only for a new password |
| 04c | 4. As an HR Manager, add someone with "Request a login from the admin": the admin gets an email; the row shows "Login requested" and "Role pending" |
| 04c | 5. As admin, open a staff profile → HMS support access → Allow for 24 hours; the staff member's Support access page shows it on |
| 04c | 6. Account Details: Owner & security shows your password age; Change asks your password, then a new one. Recent changes lists bank/contact saves |
| 04b | 0. `make migrate-up`, restart the API (it seeds the system roles), sign in as Sun's admin at http://sun.localhost:5173 |
| 04b | 1. Staff & Users → Add employee → Receptionist → name + mobile, no email → Role step shows Receptionist ticked → Login: username suggested, "Email a link" greyed → Create. The done screen shows the temporary password once; Print slip opens the slip |
| 04b | 2. In a private window sign in with that username and password: only "Choose your own password" opens. Set one: the menu shows Dashboard only (Receptionist pages come with their modules). http://sun.localhost:5173/settings says No access |
| 04b | 3. Add a nurse with an email and "Email a link": the mail is in Mailpit; set the password from it and sign in with the email |
| 04b | 4. Roles & Permissions: clone Receptionist as "Reception Lead", tick Staff › View employees, save. Give Priya the role at Main (her profile → Role → Add → Save roles). Her next page load shows Staff & Users with Main's staff only |
| 04b | 5. Add a second branch (Settings › Branches) and give someone a role there: the sidebar's hospital box becomes a branch switcher; switching changes what they see |
| 04b | 6. Row menu → Disable login: their open window is signed out at once. Reset password: the old one stops working. Deactivate: the row greys, login disabled |
| 04b | 7. Look: compare `make demo` → Staff & Users, Add employee, Roles & Permissions at 1440 and 390 px, light and dark |
| 01 | `make local-up`, open http://localhost:5173 (all `ok`); edit a `.tsx` file and see it reload |
| 12a | 1. Sign in as Sun's admin → http://sun.localhost:5173: "Set up Sun…" card shows Hospital profile, Tax & GST, Branches; click "Next up" |
| 12a | 2. Settings → Hospital profile: fill and Save; the card ticks it. Compare `make demo` → http://localhost:8090 → Settings (1440/390 px, light/dark) |
| 12a | 3. Branches: edit the main one (Open switch is locked); Add branch until the plan limit says no |
| 12a | 4. Tax & billing: amber "check with your accountant" note; change Medicines to 12, Save; the note goes, the card ticks Tax |
| 12a | 5. Hours & holidays: set Lab 06:00–05:00 → error; fix and Save; add a holiday, remove it |
| 12a | 6. Security: auto sign-out 5 → Save; wait 5 min idle → signed out with "after 5 minutes" |
| 12a | 7. Security: support access Never → console Tenant page → start support session → refused "doesn't allow" |
| 12a | 8. Sign in as staff (no admin role): no Settings in the menu; /settings shows No access |
| 12b | 1. http://sun.localhost:5173/departments: add Cardiology (clinical, head you), then Stores (support); filter Clinical / Support; switch Stores off. Compare demo → Departments |
| 12b | 2. Settings → Service prices: Add service CONS-GEN 500 in Cardiology; the department card shows it; the checklist ticks fees |
| 12b | 3. Export CSV, open in a spreadsheet, add a row and a "price: <second branch>" value, Import: toast says added/updated; pick that branch, its price shows |
| 12b | 4. Import a CSV with a bad price and a repeated code: red box lists each row; nothing changed |
| 12b | 5. Tax & billing: remove the tax type used by a price → refused "used by service prices" |
| 12c | 1. http://sun.localhost:5173/account: compare with demo pages-admin `renderAccount` at 1440/390 px, light and dark (Owner & security, Recent changes cards are not built) |
| 12c | 2. Organisation → Edit: PAN `aaacs1234f`, a GSTIN with another PAN → refused; a correct GSTIN of your state → saved, hero pill "GST registered" |
| 12c | 3. Billing contact: pick another state than the GSTIN's → refused; correct → saved; console Tenant page shows the new city/state |
| 12c | 4. Bank → Add: password asked; wrong password shows on the field; right → card shows •••• last 4, Pending; the admin's inbox (Mailpit) has "Bank account changed" |
| 12c | 5. KYC: upload a PDF and a JPG; a .txt is refused; Open shows the file |
| 12c | 6. Console (Owner or Finance) → Tenant → KYC & bank: Reject PAN with a reason → hospital page shows the reason, admin gets an email; Verify bank → hospital card says Verified. Sign in as Support: tab says No access |
| 12c | 7. Settings → Security save asks for the password again |
| 05 | 1. http://admin.localhost:5173/plans: three plans, module table below. Compare: `make demo` → http://localhost:8090/platform.html, Plans & Modules |
| 05 | 2. Hospital Pro → Edit (new version) → change the price → Save draft → Publish v2. It asks for password + code; the card shows v2 |
| 05 | 3. All Tenants → Sun's blocks icon → Choose plan → Hospital Standard. Radiology is off |
| 05 | 4. Turn Radiology on, reason "beta": it shows Extra and Billed. Turn Patients off: refused, says why |
| 05 | 5. Plans & Modules → Laboratory → Pause → One hospital, Sun. Sun's modules page shows Lab "Paused"; resume it |
| 05 | 6. Look: both pages at phone width and in dark mode |
| 04a | 1. http://admin.localhost:5173/tenants → The Sun Hospital → person icon → Invite admin, any email. The invite is in http://localhost:8025 |
| 04a | 2. Open its link: set a password and security question, then sign in at http://thesun.localhost:5173 |
| 04a | 3. "Verify it's you": under the QR code, click the local-only link; in the new tab type the emailed code (8025). The first tab signs itself in |
| 04a | 4. Accept the terms. The dashboard opens, with no second check on the next sign-in |
| 04a | 5. Name at the top → Forget this device → Sign out. Sign in by Try another way → question; then again by email code and captcha |
| 04a | 6. Forget the device, sign in, and click "This wasn't me" on the phone page: the first tab stops, and an alert email arrives |
| 06 | 1. http://admin.localhost:5173/tenants → Add tenant. Asks password + code. Type "Star Hospital": the address fills in as `star` and says it is free; try `sun` (taken) and `admin` (reserved) |
| 06 | 2. City, state → Hospital Pro, yearly, 14-day trial → switch Radiology on → Theme: Ocean; try a very light Primary (blocked); upload a PNG logo and a JPEG background |
| 06 | 3. Admin: your name, any mobile, any email → Review → Create tenant. The 5 setup steps tick off; then the page shows Overview |
| 06 | 4. http://star.localhost:5173: logo, name, colours and the background on the sign-in page; the browser tab icon if you uploaded one. The invite is in http://localhost:8025 |
| 06 | 5. Hospital page tabs: Users (counts only), Modules, Theme (change colour → the open Star sign-in page follows within 10 s), Activity, Notes |
| 06 | 6. Security → Sign out all users: a signed-in Star admin is sent to sign-in |
| 06 | 7. Look: wizard and hospital page at phone width and in dark mode. Compare: `make demo` → http://localhost:8090/platform.html, New Tenant and a tenant's page |
| 07 | 1. http://admin.localhost:5173 → a hospital → Channels. Add an Email sender: SMTP, server `mailpit`, port 1025, any from address. Send test to any address: it arrives in http://localhost:8025 and shows Live |
| 07 | 2. Configure it again: the password box says "Leave blank to keep"; save without typing one |
| 07 | 3. New template: `appointment_booked`, Email, subject and text with `{{name}}`. Routing: Appointments → Email. Send a sample: it shows Sent under Recent messages, and arrives in Mailpit |
| 07 | 4. Add a WhatsApp sender with a made-up token; Send test → Failing, with Meta's reason. Route Appointments → WhatsApp, fallback Email; add a WhatsApp template (approved); send a sample: after the retries (a few minutes) it goes by email |
| 07 | 5. Try to remove the routed WhatsApp sender: refused, with the reason. Look at phone width and dark mode |
| 07 | 6. When you have them: real MSG91 (DLT sender and flow ID) and Meta test-number details; Send test on each |
| 04a | 7. Look: sign-in at phone width and in dark mode. Compare: `make demo` → http://localhost:8090/index.html |
| 08a | 0. `make migrate-up`, then `docker compose restart api worker` |
| 08a | 1. http://admin.localhost:5173/settings: fill in a legal name, GSTIN `19AAACH1234M1Z5`, West Bengal, an address. Try GSTIN `29…` with West Bengal: refused. Save asks password + code |
| 08a | 2. Subscriptions (menu): each hospital with a plan is listed with its state and days left |
| 08a | 3. A hospital → Subscription & payments → Issue invoice now. Download it: GST invoice PDF, CGST + SGST for a West Bengal hospital, total rounded, amount in words |
| 08a | 4. Give a hospital in another state (or a GSTIN starting `29`) an invoice: IGST 18% instead |
| 08a | 5. Send reminder: the email is in http://localhost:8025; a second one within the hour is refused |
| 08a | 6. As that hospital's admin (http://sun.localhost:5173 → Subscription): plan, renewal, usage, the invoice and its PDF; the amber "renews on" banner |
| 08a | 7. Console: switch the subscription off (reason). The admin's open page goes to "Renew your subscription" on its next click; only Subscription is in the menu. Switch it on with a date: everything is back |
| 08a | 8. Look: Subscriptions, Settings, the Billing tab and the hospital's Subscription page at phone width and dark mode. Compare: `make demo` → platform.html Subscriptions, a tenant's Subscription & payments; index.html Subscription |
| 08b | 0. `make migrate-up`, then `docker compose restart api worker` |
| 08b | 1. http://admin.localhost:5173/accounts → Add account: bank (try IFSC `SBIN12`: refused), then a UPI ID. Asks password + code; the Owners' alert is in http://localhost:8025. Make the UPI default; the old default's switch then works |
| 08b | 2. A hospital → Subscription & payments → Issue invoice now. As its admin (http://sun.localhost:5173/subscription) → Pay now: bank details, UPI QR (scan it with a phone: amount and note filled in) |
| 08b | 3. Send UTR `12345` (refused), then a real-looking one with less than due and a screenshot. Send the same UTR again: refused |
| 08b | 4. Console → Payments: it's Pending, with proof (eye icon opens it). Verify without the tick (refused), then with it: "Partly paid", the subscription not extended, the admin emailed |
| 08b | 5. Send the rest plus ₹500 → Verify. If 2 Owner/Finance members exist: "Sent for second approval"; approve as the other (same person can't). Then: active a year more, ₹500 credit, receipts downloadable on both sides |
| 08b | 6. Reject one with a reason: the admin gets the email, the page shows "Not accepted" and the reason; the same UTR can be sent again. Settings → Second approval switch (Owner) |
| 08b | 7. Look: Payments, Receiving accounts, the Billing tab, the Pay dialog at phone width and dark mode. Compare: `make demo` → platform.html Payments, Receiving Accounts; index.html Subscription → Renew |
| 08c | 0. `make migrate-up`, then `docker compose restart api worker` |
| 08c | 1. As Sun's admin (http://sun.localhost:5173/subscription): the Plans card shows each plan; yours says "Current plan", Enterprise "Ask HMS to move you". Monthly/Yearly toggle changes the prices |
| 08c | 2. Console: switch Sun's subscription on with a date ~3 months ahead (it must be paid and active). Admin → Upgrade on a dearer plan: the dialog shows the difference for the days left, GST and "Charged today". Confirm: the Pay dialog opens for that invoice; the plan is not changed yet; the upgrade email is in http://localhost:8025 |
| 08c | 3. Pay part of it; console verifies: still the old plan. Pay the rest, verify: the plan changes, the menu follows, the renewal date stays the same |
| 08c | 4. Downgrade: the dialog says it starts at renewal, nothing to pay. A blue note shows it; Cancel change works. Do it again from the console (a hospital → Plan & modules → Change plan, pick a plan and cycle: the price box appears) |
| 08c | 5. Add branches over the smaller plan's limit (or pick a plan with fewer logins than you have): the downgrade is refused with the reason |
| 08c | 6. Look: Plans card, both dialogs and the note at phone width and dark mode. Compare: `make demo` → index.html Subscription (Plans, Upgrade), platform.html a tenant → Change plan |

| 26a | 1. `make migrate-up` (23), restart api and worker. Owner or Developer: http://admin.localhost:5173/deployments → Production card shows `dev` for API and Worker, DB schema `000023_deployments · applied`; Releases has one row "Live". Support: no Deployments in the menu |
| 26a | 2. Look at 1440 and 390 px, light and dark, against platform.html Deployments (Production card and Releases table only) |
| 11 | 0. `make migrate-up` (22: syscheck), then `docker compose up -d redis api worker` (Redis gets its memory limit) |
| 11 | 1. Owner: http://admin.localhost:5173/system → groups, tiles, banner; **Run all checks now** → rows refresh in < 15 s; press again at once: "less than a minute ago". TLS shows "Couldn’t run" (local) |
| 11 | 2. `docker compose stop worker` → within ~2 min open the page: Worker heartbeat red, runbook shown. `docker compose start worker` → green on the next run |
| 11 | 4. Stop the worker 3+ min, then Run all checks now twice a minute apart: an Alerts tab entry opens and an email arrives in Mailpit (8025) for each Owner and Developer. Acknowledge, then Resolve. The bell shows the count |
| 11 | 5. Hospitals tab: a live hospital without a subscription or with an admin without a security question shows its problems; click it → its page. Dashboard: failing checks at the top of Needs attention |
| 11 | 6. Look: System Check (Checks, Hospitals, Alerts) at 1440 and 390 px, light and dark, against platform.html System Map (alert strip, tiles, checkpoint rows, alert cards) |
| 11 | 3. Open a row: 24 h bars; the Run icon reruns one check. Sign in as Viewer or Support: one status per group, no Run. Finance: no System Check in the menu |
| 10 | 0. `make migrate-up` (21: audit indexes), restart api |
| 10 | 1. Owner: http://admin.localhost:5173/team → Invite member (Support). Change their role in the select: password + code asked once; they are signed out. Disable → can't sign in; Enable → can |
| 10 | 2. Team → ⋯ → Reset 2-step: a new invite email (8025); the old password stops working. Five wrong passwords → "Locked" badge → ⋯ → Unlock sign-in |
| 10 | 3. Your own row has no role select or Disable; demoting the last active Owner says "needs at least one active Owner" |
| 10 | 4. /audit: person + From/To = today ("everything Ravi did today"), Show more, Export CSV (asks password + code; then listed as platform.audit.exported). As Finance: no Export button. Open the CSV in a spreadsheet |
| 10 | 5. Hospital admin http://sun.localhost:5173/audit: sign-ins and the step-09 support session with who opened it; Export CSV. Staff: no Audit Log in the menu |
| 10 | 6. Dashboard /: tiles, Needs attention (pending payment, reset request, grace), categories, recent activity. As Viewer: no payment or request tiles. Leave it open 16 minutes: you are signed out |
| 10 | 7. Platform core end to end (i10): `make local-reset` → Owner signs in → Add tenant → admin accepts invite → invoice → admin pays → Finance verifies → reset request approved → persona read-only. Compare with `make demo` creation-flow.html |
| 10 | 8. Look: Team, Audit Log (console and hospital), Dashboard at 1440 and 390 px, light and dark; compare with platform.html Team / Audit / Dashboard and dashboard.html Audit |
| 10a | 0. `make migrate-up`, restart api and worker |
| 10a | 1. Console → a hospital → Overview: the plan card shows Storage, e.g. 0 GB / 200 GB |
| 10a | 2. Theme tab: upload a logo. Overview again: Storage shows a few KB. Remove the logo: back to 0 |
| 10a | 3. Usage tab: storage left, signed in last 30 days, users by role, feature use (empty until modules are built), "Database (estimate)" shows — until the worker's first night |
| 10a | 4. Look: Usage tab at phone width and dark mode. No demo screen: built from `src/ui/` with the demo's meter markup |
| 09 | 0. `make migrate-up`, then `docker compose restart api worker` |
| 09 | 1. Sun's admin: http://sun.localhost:5173/login → Forgot password? → your admin email → "Sent to HMS support". Keep the tab open. Team email in http://localhost:8025 |
| 09 | 2. Send again at once: "Try again in 5 min". An unknown email gets exactly the same answers |
| 09 | 3. Console http://admin.localhost:5173/requests: Waiting. Approve: the phone on file shows; without the tick it refuses; it asks password + code; a 5:00 countdown starts |
| 09 | 4. The admin's tab moves on by itself: Send the code (8025), a wrong code, then the right one; new password; the sum. "Password changed"; a second browser where the admin was signed in is signed out |
| 09 | 5. Another request, approve it, wait 5 minutes: "Time ran out". Another, reject with a reason: the tab shows the reason, the email arrives |
| 09 | 6. Admin → name at the top → Support access: allow for 24 hours. Console → the hospital → Users: "Allows support access" → Start persona, reason, no tick → password + code → Open Sun Hospital |
| 09 | 7. The new tab: violet banner, countdown, read-only; saving anything says read-only. End session. The admin's Support access page lists the visit. Turn consent off during a session: it ends |
| 09 | 8. Look: forgot pages, Access Requests, the persona dialog and banner at phone width and dark mode. Compare: `make demo` → platform.html Access Requests and a tenant → Start persona; dashboard.html with a persona started |

Fixed in 12c: `subscription` test helper `paid` added "N days + 1 hour" from now; after 23:00 IST that crossed into the next Indian day (101 days, not 100). It now uses noon IST on the target date. Same kind: `hospitalauth` TestResetBackoff crossed Indian midnight after 23:43 IST; its clock now starts at the next noon IST.
| 16b | 1. `make migrate-up`, restart API. Console: Prescriptions module on (Inventory on for the list). Menu: Prescriptions |
| 16b | 2. In a consultation (16a), "Write prescription": the diagnosis is filled in; search "dolo" in Medicine 1 and pick it; add a free-text line; for a patient allergic to Penicillin type "Amoxicillin": red allergy note. Issue → number RX-000001 |
| 16b | 3. Prescriptions › preview: letterhead, doctor's qualification and reg. no., ℞ lines. Print on A5 and on A4: only the sheet prints, sized to the paper |
| 16b | 4. On a phone: "Take photo" opens the camera; take 2 pages, name "Outside doctor…", Save to record. Open it: both pages show |
| 16b | 5. Patient record › Prescriptions tab lists both; a receptionist sees them but has no "New prescription"; a nurse at another branch sees none of this branch's |
| 16b | 6. Turn Inventory off: the medicine box says to type freely and issuing still works. Audit log: `prescription.issued/viewed/uploaded/page_opened`, no medicine names. Phone width, dark mode; compare with `make demo` → Prescriptions |
| 17a | 1. `make migrate-up`, restart API. Console: Billing module on. Settings › Tax: save the list; Settings › Prices: add "Dressing" with an 18% tax type |
| 17a | 2. Book Rahul with a doctor (fee ₹500), check in, call, complete. Billing › New bill › Rahul: the consultation is ticked. Add service › Dressing: ticked too, total includes 18% GST |
| 17a | 3. Untick the dressing: "₹… not on this bill". Hide MRN, pick Modern, Issue: number INV-…/00001, title "Bill of Supply". Open Rahul again: the dressing is still waiting |
| 17a | 4. Bill the dressing next: "Tax Invoice" with HSN/SAC and CGST/SGST lines. As an accountant give ₹50 off (asks for a reason); cancel another charge with a reason: it shows who and why |
| 17a | 5. Open two browsers on Rahul's builder with the same charge ticked; issue in both: one gets "Someone billed…" |
| 17a | 6. View a bill › Change what prints › phone on, Classic: shown again, same amounts; audit log has `bill.reprinted`. Print A4 and A5: only the bill prints |
| 17a | 7. Diagnosis: as receptionist there's no switch; as accountant it shows with a warning. Save a setting "OPD short", make it default (admin). Patient record: Visits tab, and "New bill" button |
| 17a | 8. Phone width and dark mode; compare with `make demo` → Billing and Payments › Invoice Template |
| 17b | 1. `make migrate-up`, restart API. Billing: a due bill has "Collect". Collect ₹200 by UPI with a reference: toast with RCT-…/00001; badge "Part paid", due drops |
| 17b | 2. Collect the rest in Cash, type cash given ₹1,000: "Give back …". Badge "Paid"; the bill view lists both receipts; print one: A5 slip with amount in words |
| 17b | 3. As receptionist: no "Issue refund" or "Cancel bill". As accountant: Issue refund ₹50 needs a reason; audit log `bill.refunded` |
| 17b | 4. Refund the rest; then "Cancel bill" with a reason: CN-…; badge "Cancelled". Patient's builder shows its charges again; bill them on a new bill |
| 17b | 5. Day-end report (accountant): bills, billed, UPI/Cash/Card (cash shows refunds as "− …"), net, drawer cash, still due, waiting to be billed. Type cash counted: "Differs by …" |
| 17b | 6. Close the day. Then: collect → "Today is closed…"; New bill → issue refused. Report shows "Closed by …". Print the report |
| 17b | 7. Phone width and dark mode; compare with `make demo` → Billing (Collect payment, Issue refund, Day-end report) |
| 17c | 1. Restart API (local). Payment Gateways: Razorpay card + "Test gateway". Connect Test gateway with key secret "bad": refused; with anything else: "Connected · Test mode", Default. Configure again: secrets blank, webhook address shown |
| 17c | 2. Billing › view a due bill › Send payment link: wrong number refused; create: QR, "Test mode", Copy, Share on WhatsApp opens WhatsApp with the message |
| 17c | 3. Open the link in another tab (fake checkout page) › Pay by UPI: "Paid ✓". Within seconds the open link shows "Paid at …", the bill is Paid, receipt RCT-… by "Online". Reload the checkout page: still paid, one payment |
| 17c | 4. Collect payment › UPI › Show UPI QR: QR for the due, 20 minutes; pay it from the checkout page; the QR dialog turns to paid |
| 17c | 5. Payment Links page: tiles, filter Pending/Paid/Expired, open, cancel a pending link (then its checkout page says closed). Payment Sheet: the online payments with fee, GST, net; Export CSV opens in a spreadsheet |
| 17c | 6. Optional, real Razorpay test account: connect with rzp_test keys, add the webhook address + secret in Razorpay's dashboard (needs a public address, e.g. a tunnel), pay a link with Razorpay's test UPI |
| 17c | 7. Phone width and dark mode; compare with `make demo` → Payments › Gateways / Payment Links / Payment Sheet |
## Gaps to fix later
| Found in | Gap | Proposed fix | Fix by |
|---|---|---|---|
| 24c | Hindi and Bengali cover the menu, sign-in, home, bell, search, tour and helper (10 of 31 helper answers). All other pages, the patient portal, messages from the server and prints stay in English; dates and numbers keep the English format | Native speaker reviews what is there, then translate page by page, the patient portal first | before selling in Hindi/Bengali |
| 24c | Demo parts not built: messages menu, hospital-wide notices in the bell | Needs an internal messaging decision | on request |
| 24a | Demo parts not built: notices, insurance receivables, joiners and anniversaries, 14-day turnout, swap and reminder buttons on the home; Open slots leads to the calendar, not a filled-in booking | Notices with 24c; the rest on request | 24c |
| 24b | Analytics is for one branch at a time; doctor ratings (demo) left out: nothing collects them; the PDF prints names in Latin letters only | An all-branches view and an embedded font on request | Later |
| 23 | Everyone registered with one number sees each other's records; a recycled number shows the old owner's until the desk changes it | A per-patient "not on the portal" switch | before launch |
| 23 | The hospital must add a message template `portal_code` (purpose OTP) and a channel, or no codes are sent (the sign-in page says so) | HMS support adds it when setting up channels | 07 setup / 18 |
| 23 | Roles of hospitals that already exist don't get `portal:approve` by themselves | Admin ticks it in Roles | at go-live |
| 23 | No alert or badge for staff when a family request arrives | Badge on the menu entry | on request |
| 23 | Someone else can use up a number's codes for the day | Accept, or add a captcha | 18 |
| 23 | Behind a proxy all patients share one IP limit (same as 02a) | Read the real address from Caddy | 18 |
| 23 | No privacy-notice acceptance on first sign-in (DPDP) | A lawyer's text with the terms (G20) | before launch |
| 23 | No teleconsult, "Pay all" or medicine refill (demo has them) | Own steps | later |
| 22b | Default PF/ESI/tax rates and the sample sheet aren't confirmed by an accountant | Accountant checks `sample.csv` and the Rates page | before the first real pay run |
| 22b | No Form 16, tax declaration, old tax regime, or the higher TDS when a PAN is missing (the Salaries page shows "No PAN") | Add after the accountant's answer | before launch |
| 22b | No bonus, overtime, advances, arrears or one-off additions/deductions; no correction of a published month except by unpaid days in the next one | Extra lines per run | on request |
| 22b | ESI stops the month the gross passes the limit; the law keeps someone covered to the end of the 6-month period. States with a special month for professional tax (Maharashtra, February) need the table edited that month | Contribution periods; per-month table | before launch |
| 22b | A month processed before its end counts the days to come as paid; absences after that aren't recovered by themselves | List them in the next run | on request |
| 22b | No PF/ESI return files (ECR); the bank file is one general format | Per bank / portal format | on request |
| 22a | Check-in has no location check; no biometric device or CSV import of punches | Geofence per branch; import page | on request |
| 22 | HR dashboard and Employee home from the demo aren't built | Comes with role dashboards | 24 |
| 22 | The last working day is kept in Salaries, not on the staff page where someone is marked as left | Ask for it when deactivating | later |
| 21b | Roles a hospital already has don't get new permissions by themselves (true for every step) | Tick them in Roles & Permissions, or a one-time top-up of unedited system roles before launch | 18 |
| 21b | No alert to the store when an urgent request arrives; the page updates when reopened or focused | Live stream like the bed board | on request |
| 21b | Other modules (lab, billing, admissions) don't check that a patient record was merged away; only stock use does. The lists never offer such a record | Check `patients.Summary.Merged` in each | 18 |
| 21b | Schedule H1 medicines used on a ward aren't written to the H1 register (pharmacy sales are) | Ask the pharmacist whether ward use must be listed | before launch |
| 21 | No advance deposit at admission, no interim bill | Billing deposit ledger | 17 follow-up |
| 21 | No nursing notes, vitals charting, medication administration (MAR) or doctor rounds for inpatients | Nursing module | later |
| 21 | No ER charges (consultation, procedures) posted automatically; add them from Billing | ER tariff codes | later |
| 21 | No menu badge for active ER cases; the board itself is live | Small | later |
| 21 | Bed reservations/booking ahead and housekeeping task list not built | Demo doesn't have them | later |
| 21 | MLC (medico-legal) is a flag only: no police intimation form or MLC register print | Legal format per state | later |
| 20 | Customer credit (khata) not built: the demo's "Credit" pay button is left out | Module `khata` (P7) | after launch |
| 20 | POS customer is free text: it isn't linked to a registered patient (dispensing from a prescription is) | Patient search box on the POS | 24 or on request |
| 20 | No sales charts (demo daily-sales line, share doughnut, sparklines, per-pharmacy analytics modal): tiles and tables only | Analytics (24) builds daily summary tables | 24 |
| 20 | UPI at the counter is "charge when it shows on the phone"; no QR on the POS (counter QR exists in Billing's gateways) | Reuse 17c counter QR for pharmacy slips | 26b |
| 20 | Slip printed from the browser (A5), not the admin's invoice template; not sent on WhatsApp | Reuse billing templates + notify template `pharmacy_slip` | 26b |
| 20 | Drug licence number of the pharmacy is not stored/printed | Field on the pharmacy + slip | on request |
| 20 | Scan prescriptions: the dispense dialog shows the page count, not the photo itself | Open the page viewer from the dialog | 24 |
| 20a | No demo screens for transfers, adjustments approvals, suppliers, purchase orders, stock places: built from the kit | Compare with the rest of the app | — |
| 20a | Expired batch can't be created on purpose to test the expired path by hand (GRN refuses past expiry) | Tests cover it with a fake clock | — |
| 19c | No DICOM viewer or PACS link; images are photos/PDFs. Patient link shows text only | PACS/DICOMweb integration and a viewer link when a hospital has one | After launch |
| 19c | Modality "In use / Free" is from scans in progress, not real machines; no room/slot clash check | Machines and slot calendar per modality | 21b or later |
| 19b | Report is printed from the browser (A4), not a PDF file attached to email; no logo/signature image on it yet | Worker PDF with the hospital logo and the pathologist's signature image | 26b |
| 19b | Critical alert goes only to the ordering hospital doctor; no escalation if nobody acknowledges | Escalate to the department head after N minutes (worker job) | 21 |
| 19a (17c) | The payment-link QR polled every 4 s, which broke the no-polling rule (a poll keeps an idle session awake): now the cashier taps "Check payment" | A billing live stream (Redis + SSE like the OPD queue) that says "paid" when the webhook lands | 21 or 26b |
| 19a | Labels print through the browser dialog; no direct ZPL to a thermal printer | Browser printing works with any driver; ZPL only if a hospital asks | After launch |
| 17c | Payment links can't be sent by SMS/WhatsApp/email from the server, no auto-reminders, no part-payment links | Notify templates `payment_link`, `payment_reminder` | 26b |
| 17c | Advance/deposit links without a bill; patient credit balance | Deposits ledger with IPD | 21 |
| 17c | Settlements view (UTR, bank) and payment routing rules (UPI / international / fallback) from the demo | Razorpay settlements API; routing table | After launch |
| 17c | Gateway refunds go back as a counter refund record; the money must be refunded in Razorpay's dashboard by hand | Razorpay refund API from the refund dialog | After launch |
| 17b | Full patient statement (every charge, bill, payment, refund) not built | Statement view on the patient's Billing tab | 17c |
| 17b | Floating Pay/Collect button on the patient profile, and "pay several bills at once" (demo `openDues`) not built; collect is per bill | Dues dialog reusing CollectDialog per bill | 17c |
| 17b | Day close doesn't email the report to the accounts team (demo toast) | Notify template "day_closed" | 26b |
| 16a | Full WHO ICD-10 list (~12,000 codes) not loaded; only ~190 common codes | Console import of the WHO file into `icd10_codes` | 18 or on request |
| 16a | Doctor "My Day" and Clinical Overview widgets (demo dashboard) not built; the Consultations list is the doctor's day | Dashboard cards | 19 |
| 04d | Ownership codes by SMS/WhatsApp need the hospital's `ownership_code` template; an admin with neither email nor channel can't receive ownership | HMS support adds the template with the channels | 07 setup |
| 04c | A staff code by SMS/WhatsApp needs the hospital's `password_reset` template approved; without a channel and email, no code can arrive (the page can't say so) | HMS support adds the template when setting up channels; admins give a new slip | 07 setup |
| 04b | The wizard has no doctor fields (specialty, registration no., fee) and no salary | Doctors (14) and payroll (22) add them to the employee record | 14, 22 |
| 04b | Permission picker groups have no icons, and catalogue labels are English from the server | Map group icon names to Lucide icons; translate labels by key | 18 |
| 04b | No "View as" explainer card on Staff (demo `explainerHTML`), no "Full profile" page | Demo-only teaching aids / later HR profile | 22 |
| 12a | IP allow list for the hospital network | Needs the real client IP from Caddy | 18 |
| 12a | Settings page has no logo upload (demo has one) | Logo is the platform theme (06); Account Details shows it but doesn't upload it either; add an upload through `tenant` | on request |
| 02a | Behind a proxy everyone shares one IP address, so they share the limit of 10 sign-ins per 15 minutes | Read the real address from Caddy only | 18 |
| 03 | Live, `hms_app` and `hms_admin` need secret passwords (locally: `tools/local-roles.sql`), and the migration needs a database superuser to create them | Set both in the deploy steps | 18 |
| 03 | "Notify Tenant Admin" on switching a hospital off isn't built | Add the checkbox once admins and channels exist | 07 |
| 04a | The terms are a draft I wrote | A lawyer supplies the text (G20); a new version asks every admin again | 18 |
| 04a | A real phone can't open the QR link locally: it can't reach `*.localhost`. There is a local-only link instead | Test with a phone on staging | 18 |
| 06 | No real S3 bucket yet | Before staging: create bucket `hms-files` (any name) in `ap-south-1`, Block Public Access on, default encryption on; an IAM user allowed only `s3:GetObject/PutObject/DeleteObject` on it; put S3_BUCKET, AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY in the server's env | 18 |
| 06 | Backups are not on S3 yet | A second bucket with versioning, in 18's backup step | 18 |
| 06 | Storage used isn't measured | 10a | 10a |
| 06 | Patient count isn't on the hospital page | Comes with patients | 13 |
| 07 | MSG91 and Meta are tested against fakes only | Send test with real accounts (manual test 6) | 18 |
| 07 | Hospital codes and invites still go by the platform's email | Route them through the hospital's OTP channel once SMS is live, if wanted | 12 |
| 04a | No module has a hospital page yet, so a menu entry disappearing is only proven by a test | Seen for real with the first module's page | 12 |
| 08a | The staff "contact your organisation" screen is proven by tests only | Check it with a real staff login (04b manual test 7) | 04b |
| 08a | Clock-driven changes (reminders, grace, expiry) can't be seen live without waiting days | Tests use a fake clock; locally, switch off/on in the console instead. Add a local-only "run the daily job now" command if wanted | 08b |
| 08b | A verified payment can't be reversed (bounced cheque, wrong match): GST credit notes need the accountant's rules (G35) | Credit notes `HMS/CN/26-27/0001` reversing the invoice's paid amount, with maker–checker | 17a (with G35) |
| 08b | No bank-statement import: Finance matches by eye | CSV import that ticks matching UTRs | 19+ |
| 08b | The `subscription:extend` without-payment approval list and the payments queue have no dashboard warning yet | Dashboard card | 10 |
| 08c | Seeing a downgrade apply at renewal needs waiting for the invoice date (15 days ahead) | Tests use a fake clock; a local-only "run the daily job now" command would help | 10 |
| 08c | A waiting upgrade whose invoice is never paid stays waiting; its invoice stays open | Credit note cancels it (G35) | 17a |
| 08c | Billed extra modules still have no price, so plan changes don't price them | Add-ons price list | 19+ |
| 10a | No server disk meter yet | System Check | 11 |
| 10a | No hospital-side storage meter or 90% warning email | Hospital Subscription page + notice | 19 |
| 09 | No hospital audit-log page yet: the hospital sees support sessions on Support access only | Audit page with settings | 12 |
| 09 | Reset codes go by email only | WhatsApp/SMS through a platform channel | G8 / 18 |
| 09 | The dashboard has no "pending resets" card | Dashboard card | 10 |
| 16b | Not sent to the patient on WhatsApp yet (pharmacy send is built in 20) | Notify template | 18 |
| 16b | A page uploaded but never saved stays in storage (counted) | Nightly cleanup of loose pages older than a day | 19 |
| 16b | No drug–drug interaction check; allergy check is by words only | A drug database | later |
| 17a | No payments, receipts, refunds, credit notes, day close or gateways: every bill shows "Due" | Step 17b | 17b |
| 17a | No interim bill (admitted patients) or full statement document | With IPD charges | 21 / 17b |
| 17a | Bills show payer "Self"; insurer / TPA comes with insurance | Insurance module | later |
| 17a | Pharmacy and bed charges don't exist yet (lab posts since 19a) | Their steps post charges through the same table | 20–21 |
| 17a | Day close doesn't yet list patients with unbilled charges (the Billing page shows the total waiting) | Day close | 17b |
