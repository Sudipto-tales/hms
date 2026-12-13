# Status

**Current step:** 06–11 and 26a built, not user-tested: **Phase A (platform) is complete** pending the user's tests. 12a, 12b and 12c built, not user-tested. **04b and 04c built, not user-tested.** **04d built, not user-tested** (owner + two-code transfer, user's choice 2026-12-13). Next: 14 Doctors. G30 decided: manual KYC. **Mode:** building. **Auto mode:** ON since 2026-12-11.
**Before anything:** read [DEFERRED](./DEFERRED.md). Frontend notes: end of i02.
**Demo copied from:** commit `08b07fc`. If the demo changes, say which screens to update.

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
| 16 | Consultations, prescriptions | i16 | pages-care: `renderConsult`, `encounterHTML`, `renderRx`; pages-rxscan: `openUpload` | Signed record can't change |
| 17a | Charges, bill builder | i17 | pages-ops: `renderBilling`; pages-invoice: `classic`, `minimal`, `modern` | Unticked charge stays unbilled |
| 17b | Payments, gateways, day close | i17 | pages-admin: `renderGateways`, `renderSheet`, `renderLinks` | Book → see doctor → pay |
| 18 | Launch | i18 | — | Full check on staging; restore tested |
| 19 … 26 | Growth: 19, 20a, 20, 21, 21b, 22, 23, 24, 25, 26 | the step's file | look up in INDEX-demo.md | its "Client demo" |

## Done
| Step | Date | Auto checks | User tested | Notes |
|---|---|---|---|---|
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
