# 24 — Role dashboards, analytics, notifications centre, assistant, media storage

## Purpose
This step adds the finishing layer the demo shows across the app:
- a home screen for each role,
- hospital analytics,
- the bell and messages menus,
- the AI assistant,
- per-user media storage,
- language switching.

**Demo reference:** `pages-dash.js` (Doctor My Day, Front Desk, Finance Desk, HR, Employee home), Dashboard › Analytics, notifications/messages dropdowns, command palette, first-run tour, `assistant.js`, `pages-extras.js` (media storage), language menu.
**Depends on:** the modules whose data they show (13–22).
**Gaps to decide first:** G32.

## What we build
| Part | How |
|---|---|
| Role dashboards | A widget registry: each module registers widgets with a permission; the home page shows the widgets for the user's role. Tiles hide when a module is off |
| Analytics | Revenue by department/service, doctor productivity, footfall, dues, stock value; PDF/CSV export (worker job). Read from daily summary tables built by a nightly job, so busy screens stay fast |
| Notifications centre | `user_notifications` table, bell + unread count over SSE; modules publish events (report ready, leave approved, low stock) |
| Command palette | Global search (patients, staff, pages) with ↑↓ Enter; permission-filtered |
| Tour and hints | First-run tour per role; dismissed state per user |
| AI assistant | v1: answers "how do I…" and jumps to pages, using a page/permission index (no patient data sent). Later: Claude API over the hospital's own data, with a DPDP review first |
| Media storage | Per-user setting: keep downloads on the device, or a Google Drive / OneDrive / Dropbox folder link (as the demo) |
| Languages | All strings through i18n from step 02; add Hindi and Bengali translations here |

## Client demo
Log in as each role and see a different home. The accountant exports the month's revenue PDF. Type
"Rahul" in the command palette and jump to his profile. Ask the assistant "how do I add a doctor?":
it opens the right page.

## Done when
- [x] No dashboard query > 500 ms on 1 year of data for a mid hospital. (Measured 2026-12-18 on 73,000 bills and visits, 110,000 lab tests, 30,000 patients: slowest home list 47 ms (lab), trend 183 ms, dues 161 ms.)
- [x] The assistant never sends patient data outside the system in v1.

## As built (24a: role homes)
- `frontend/src/modules/hospital/HomePage.tsx` holds the widget registry (`WIDGETS`: view, module, permission) and the layout per home (`HOMES`). Widgets live in `home/`: `visits`, `money`, `people`, `work`; each loads by itself inside an error boundary.
- `kindOf` (`home/home.ts`) picks the home from **permissions**, not role names, so a hospital's own roles get one. A module that is off or paused has no widgets, and nothing is asked of it.
- Widgets read the module's own routes. The only new one: `GET /billing/trend` (`report:finance`): 14 days billed and collected, modes, everything owed. Owed follows `moneyOf`: refunded money is owed again until a credit note.
- Charts: `ui/Bars.tsx` (no library; tooltip on hover and focus, same figures as a table).
- A new module adds its widgets to `WIDGETS` and `HOMES`.

## As built (24b: analytics)
- `internal/reports` owns `report_days` (one total per branch, day, kind, key) and `report_state`. Each module gives its own days through `Facts` (billing, pharmacy, appointments; type in `internal/facts`). A new money source adds a `Facts` and joins `collect`.
- Job `reports:daily` (01:30 IST, every hospital) rebuilds the last 3 finished days; the first run builds everything. Days after `built_to`, today included, are read live, so a missed night is slow, never wrong.
- A credit note or return counts on its own day, so past days don't change. Amounts include tax; counter sales are in revenue, sales put on a patient's bill are counted with the bill.
- `GET /analytics?period=month|last_month|quarter|year` and `/analytics/export?format=csv|pdf` (`report:finance`, module `reports`, audited). Compared with the same stretch of the period before.
- Measured on 73,000 bills in a year: two years of totals 65 ms, dues 161 ms; the same year straight from bill lines 2.1 s.

## As built (24c: bell, search, tour, helper, storage, languages)
- `internal/personal` owns `user_notifications` and `user_preferences`; every route is the signed-in person's own, and the HMS team viewing as someone gets 403.
- **Bell:** a module has a `Bell` field (`personal.Bell`) and calls `Ring` **after** its transaction, with a `Notice{Kind, Params, Link, Once}`. Params are numbers, dates, counts and colleagues' names, **never a patient's name**. `Once` = not again while the same one is unread. `hospitalauth.Holders` finds who holds a permission at a branch (admins only when nobody else does). Kept 90 days. New ones arrive over `GET /me/notifications/stream`.
- **A new kind** needs: the `Ring` call, its text in `me.kinds` (en, hi, bn) and its icon in `personal/Bell.tsx` (`LOOK`); a kind without an icon is not shown.
- **Search** (`Palette.tsx`, Ctrl K): pages from `visible(MENU)`; patients and staff through their own routes, asked only with the permission.
- **Tour** (`Tour.tsx`): points at `data-tour` elements, leaves out what is missing; `toured` is kept with the login; replay from the account menu.
- **Helper** (`help.ts`, `Helper.tsx`): a list of questions, their words and the page each leads to. No request is made and nothing is stored (tested). A new page adds a topic to `TOPICS` and `helper.topics`.
- **Media storage:** a checked link to the person's own folder; files still download to the device. No file is sent to a cloud by HMS.
- **Languages:** `i18n/hi.ts`, `bn.ts`, loaded when chosen; a missing key shows in English. Translated so far: common texts, menu, sign-in, home, bell, search, tour, helper. The sign-in page's choice stays in that browser; the login's choice wins once saved.

## Notes / decisions
