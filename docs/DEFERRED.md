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
| 04b | Nobody can assign a role holding permissions they lack. So in practice only the Admin assigns most roles | Approved fix against self-promotion | Low |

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
| 05 | 7. Menus and the 403 on a real hospital page: only after 04a, which adds hospital sign-in |

## Gaps to fix later
| Found in | Gap | Proposed fix | Fix by |
|---|---|---|---|
| 02a | Behind a proxy everyone shares one IP address, so they share the limit of 10 sign-ins per 15 minutes | Read the real address from Caddy only | 18 |
| 03 | Live, `hms_app` and `hms_admin` need secret passwords (locally: `tools/local-roles.sql`), and the migration needs a database superuser to create them | Set both in the deploy steps | 18 |
| 03 | "Notify Tenant Admin" on switching a hospital off isn't built | Add the checkbox once admins and channels exist | 07 |
| 05 | A hospital's menu hiding what is off can't be shown yet: there is no hospital sign-in or menu | `auth/me` sends the modules | 04a |
