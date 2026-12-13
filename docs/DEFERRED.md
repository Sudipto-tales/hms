# Deferred

Filled in auto mode. Nothing here blocks the next step. Delete a row once the user settles it.

## Decisions taken, change if you disagree
| Step | Decision | Why | Cost to change |
|---|---|---|---|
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
| 11 | A web test failed once under load during `make check` and passed in the next 7 runs; name not caught. If it comes back, raise that test's wait | Flaky timing | Low |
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

## Gaps to fix later
| Found in | Gap | Proposed fix | Fix by |
|---|---|---|---|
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
| 08a | The hospital's sign-in page and the patient portal don't say the subscription has ended | Portal stays open by design (13/23); sign-in shows the ended screen after it | 23 |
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
