# Deferred

Filled in auto mode. Nothing here blocks the next step. Delete a row once the user settles it.

## Decisions taken, change if you disagree
| Step | Decision | Why | Cost to change |
|---|---|---|---|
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
| 05 | Changing a hospital's plan applies at once and needs password + code. Paying the difference comes in 08 | No invoices yet | Low |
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
| 08a | Seller details (legal name, GSTIN, state, address, prefix) are entered in console Settings → Invoicing by an Owner, with password + code. No invoice is issued before | User's choice, 2026-12-12 | Low |
| 08a | GST 18%: CGST + SGST 9% each when the hospital's state code equals the seller GSTIN's, else IGST. The hospital's GSTIN decides its state when it has one. Tax on the total, to the paisa; the total rounds to the rupee with a "Round off" line | G11 defaults; the accountant still checks (G35) | Low |
| 08a | Invoice numbers `PREFIX/26-27/00042`, one series per prefix and financial year (April), no gaps | G11 proposal | Low |
| 08a | SAC 998314 on every line, as in Doc 08 §7 | Doc 08; ask the accountant if SaaS should be 998315 or 997331 | Low |
| 08a | States: trial/active → due when the invoice goes out (15 days ahead) → grace at the renewal date → expired 7 days later. Archive: Owner, 90 days after the end | Doc 08 §6; "due" here means "invoice out" | Low |
| 08a | No trial: invoiced at once and in grace straight away, so 7 days to pay | Nothing is given free by accident | Low |
| 08a | A plan chosen in the console (not the wizard) bills yearly | No cycle is asked there | Low |
| 08a | Custom-price plans (Enterprise) get no automatic invoice; the Billing tab says why | Nothing to price them by yet | Low |
| 08a | The invoice has the plan line only; billed extra modules have no price yet, so add-on lines wait for the add-ons price list | G11 "add-on lines": no prices exist | Low |
| 08a | Switch on without payment: Owner only (`subscription:extend`) until maker–checker (G14) comes in 08b | Doc 08 says it needs a second approval | Low |
| 08a | Reminders 15/7/3/1 days, grace, ended, 90-day final: from HMS's own mailer to the hospital's admins, once each. A day the run missed isn't sent late. Daily run 09:00 IST | G23, G8 | Low |
| 08a | PDF: A4, core font (Rs. not ₹), made on first download and kept; an issued invoice and its PDF never change (database trigger) | No Chrome on the server | Low |
| 08a | Staff can't open the Subscription page; when it has ended they see the first admin's name and phone | Doc 08 §6 | Low |
| 08a | Usage card shows logins and branches; patients, storage and messages wait for 13, 10a, credits | No numbers for them yet | Low |

## Your manual tests, not done yet
| Step | Test |
|---|---|
| 01 | `make local-up`, open http://localhost:5173 (all `ok`); edit a `.tsx` file and see it reload |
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

## Gaps to fix later
| Found in | Gap | Proposed fix | Fix by |
|---|---|---|---|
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
| 08a | No staff accounts exist yet (04b), so the staff "contact your organisation" screen is proven by tests only | Seen for real once staff exist | 04b |
| 08a | Clock-driven changes (reminders, grace, expiry) can't be seen live without waiting days | Tests use a fake clock; locally, switch off/on in the console instead. Add a local-only "run the daily job now" command if wanted | 08b |
| 08a | The hospital's sign-in page and the patient portal don't say the subscription has ended | Portal stays open by design (13/23); sign-in shows the ended screen after it | 23 |
