# 06 — New-hospital wizard, provisioning engine, theme (module P1)

## Purpose
This turns "create a hospital" into a single guided flow that leaves the hospital **ready to use**:
- branch, departments and roles seeded,
- plan applied,
- theme set,
- Tenant Admin invited.

It replaces the quick-create form from step 03. Sales and onboarding will use it every day.

Design: [Doc 01 §4](../01-tenancy-and-architecture.md), [Doc 05 §5](../05-saas-admin-and-tenant-administration.md), [Doc 08 §3, §5, §9](../08-platform-console.md).

**Depends on:** 04, 05.
**Gaps to decide first:** G13 (trial / no self sign-up), G15 (file uploads: logo), G20 (terms versions).

## What we build

### Migrations
| File | Tables |
|---|---|
| `000011_provisioning` | `seed_templates` (category, version, content jsonb: departments, roles, tax rules), `provisioning_runs` (tenant, status, steps jsonb, error) |
| `000012_theme_files` | `tenant_themes` (primary, accent, logo_key, favicon_key, login_bg_key, display_name, updated_by), `files` (tenant, key, type, size, sha256, uploaded_by) |
| `000013_tenant_notes` | `tenant_notes` (platform only) |

### Provisioning engine (Asynq job)
A job `tenant:provision` with steps that are **safe to re-run** (each step checks "already done?"):
1. Create the tenant (status `provisioning`) + the first branch.
2. Apply the plan version → `tenant_modules`.
3. Apply the category's seed template: departments, system roles, tax rules.
4. Save the theme.
5. Create the Tenant Admin user + send the invite.
6. Set status to `setup`.

Each step's progress is recorded in `provisioning_runs`. A failed step can be retried from the console.

### File service (`internal/files`)
Upload through the API → check type by content and size → store in S3 (MinIO locally) under
`tenant/<id>/…`. Downloads go through short-lived signed URLs.

### Theme
- Store only `primary` and `accent`. Shades 50–900 are generated on the frontend.
- WCAG AA check (white text on primary ≥ 4.5:1) on the frontend **and** the API.
- The tenant app loads the theme as CSS variables from `GET /api/v1/app/tenant`.

### Screens (console)
- **Wizard:** Basics (name, slug with a live availability check, GSTIN, state, time zone, contacts) → Plan (+ optional trial) → Modules (plan defaults + overrides) → Theme (presets, colour pickers, logo upload, live preview) → Tenant Admin (name, email, phone) → Review → Provision (live step progress).
- **Hospital details:** Overview, Users (counts only), Modules, Theme, Security, Activity, Notes, Danger zone. Subscription and payments tabs arrive in step 08.

## How (in order)
1. File service + MinIO in Compose (update implementation/01).
2. Seed-template format + the Hospital template.
3. Provisioning job + `provisioning_runs` + retry endpoint.
4. Theme API + contrast check.
5. Wizard UI (one form state across the steps; each step validates on the server before moving on).
6. Hospital details page.
7. Test: provision, then kill the worker in the middle, then retry. The result must be complete and have no duplicates.

## Client demo
1. Go through the wizard for "Star Hospital": choose the Teal theme, upload a logo, pick Hospital Pro.
2. Watch the provisioning steps tick off live.
3. Open `star.localhost:5173`: the login page shows the logo and colours. The Tenant Admin invite is in Mailpit.
4. Open Hospital details: modules, theme, user counts, activity.

## Done when
- [x] Provisioning can be re-run safely and the "fail in the middle" test passes.
- [x] The wizard rejects reserved or taken slugs and colours that fail the contrast check.
- [x] Hospital details shows no patient data, only counts.

## Notes / decisions
Built 2026-12-12. Read before storing any file:
- Files: `internal/files` (`Put`, `Record`, `Link`, `Remove`, `Image`). Keys are `tenant/<id>/…`; every file has a row in `files` (tenant table, RLS). Never make a bucket public; give pages `Link` (signed, 1 h).
- Live: Amazon S3 `ap-south-1`. `S3_ENDPOINT` is refused outside local; locally RustFS at :9000 (tests :9100), region also `ap-south-1`.
- Provisioning: `internal/provision`, Asynq task `tenant:provision`. Steps departments → plan → theme → admin → open; each is safe to repeat and noted in `provisioning_runs.done`. Add a step at the end, never in the middle.
- Hospital app theme: `/app/tenant` returns `theme` or null; `lib/theme.ts` sets the `--brand-*` colours, so `teal-*` classes follow the hospital's colour.
