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
- [ ] No dashboard query > 500 ms on 1 year of data for a mid hospital.
- [ ] The assistant never sends patient data outside the system in v1.

## Notes / decisions
