# 05 — Plans, module catalogue and feature switches (module F4)

## Purpose
This step makes the product **configurable and sellable**. A plan decides which modules and limits
a hospital gets, and the API and UI hide anything that isn't switched on. After this, each new
module just registers itself and works with plans straight away.

Design: [Doc 01 §3](../01-tenancy-and-architecture.md), [Doc 08 §1–2](../08-platform-console.md).

**Depends on:** 03 (and 04 for the permission filter).
**Gaps to decide first:** G12 (limit enforcement).

## What we build

### Migrations
| File | Tables |
|---|---|
| `000009_plans` | `modules` (key, name, category list, group, depends_on[]), `plans`, `plan_versions` (price_m, price_y, limits jsonb, modules[], version, published_at), `addons` |
| `000010_module_config` | `tenant_modules` (computed result: tenant, module_key, enabled, source = plan/override/addon), `tenant_module_overrides` (reason, billed), `module_settings` (tenant/branch, module_key, settings jsonb) |

### Module registry (Go)
```go
modules.Register(modules.Module{
    Key: "opd", Name: "Appointments / OPD",
    DependsOn: []string{"patients", "doctors"},
    Permissions: []string{"appointment:create", ...},
    Routes: opd.Routes,
})
```
At startup the registry is synced to the `modules` table. The same registry later feeds the System Map (Doc 09).

### Enforcement
- **API:** middleware `requireModule("opd")` on the module's route group. Off → 403 `module_disabled`.
- **UI:** `auth/me` returns the enabled modules. Menus and routes are hidden for disabled modules.
- **Permissions:** the role picker shows only permissions of enabled modules. Turning a module off keeps role data but makes those permissions inactive.
- **Limits:** a `limits.Check(ctx, "branches")` call before creating a branch or user. Over the limit → 402 `limit_reached` with an upgrade hint.
- **Dependencies:** a module can't be turned on without the modules it depends on.

### API
- Platform: `plans` CRUD + `plans/{id}/publish` (creates a new version), `modules` (list), `tenants/{id}/modules` (view + overrides with a reason).
- App: included in `auth/me`; `subscription/usage` (usage vs limits).

### Screens
- **Console:** "Plans & Modules" page with the module × plan matrix and price/limit editing (a re-auth popup when changing prices); a Modules tab on the hospital.
- **Hospital app:** menus follow the enabled modules; a Usage card on the Subscription page (full page in step 08).

## How (in order)
1. Tables + registry + startup sync. Seed the Hospital Standard / Pro / Enterprise plans from Doc 08 §1.1.
2. A function `ComputeTenantModules(tenant)` = plan modules + add-ons + overrides. Store the result in `tenant_modules` and cache it in Redis.
3. Middleware + `auth/me` changes + frontend guards.
4. Limit checks on branch and user creation.
5. Plan versioning: editing a published plan creates a new draft; existing tenants keep their version.
6. Tests: a disabled module returns 403; an override turns a module on; the dependency rule; the limit is reached.

## Client demo
1. On "Hospital Standard", Sun has no Radiology menu, and its API returns 403.
2. The Platform Admin adds a Radiology override with the reason "beta": Sun's menu shows Radiology on the next page load.
3. On Standard (2 branches), creating a 3rd branch shows "Upgrade your plan".
4. Change the Pro price: the change asks for password + code again, and the existing Pro tenants keep the old price version.

## Done when
- [x] Every registered module has an on/off integration test.
- [x] Plan versions are immutable once published.
- [x] Overrides show "Extra" on the tenant and are marked `billed` for invoicing (used in step 08).

## Notes / decisions

- 2026-12-11: built. Tests: `internal/modules/*_test.go`, `plans.test.tsx`. Migrations are 000006 and 000007.
- **A module's routes (later steps):** `in := hospital.Module("lab", mods.Gate)`, then `in.Handle(…)`. Off → `403 module_disabled`,
  paused → `503 module_paused`, 10 requests already running → `503 module_busy`. Also set `Built` on its line in `catalogue.go`.
- **04a:** `auth/me` sends `mods.State(ctx, t).Modules` (`on` / `paused`; missing = off); the menu hides what is missing.
- **Before adding a branch or a login:** `mods.RoomFor(ctx, tx, t, modules.Branches, count)` inside the same transaction → `402 limit_reached`.
  `modules` imports `tenant`, so code in `tenant` must get it through an interface.
- The catalogue is code, not a table; a hospital's modules are worked out when asked and cached for a minute, not stored.
- A plan's price is in paise before GST; null = custom. A limit of null = unlimited.
- Moved to their first user: `addons` (08), `module_settings` (12), the hospital's Usage card (08a), permissions per module (04b).
