# 25 — Setup Flows designer (module P7)

## Purpose
This lets the Platform Owner **design the onboarding checklist** each category of tenant follows,
without code:
- steps from a library, required or optional,
- versioned publishing,
- tracking of hospitals stuck in setup, with nudges and an assigned specialist.

Step 12 built a fixed checklist; this step makes it editable.

**Demo reference:** console › Setup Flows (designer, preview as tenant, tenants in setup).
**Design:** Doc 09 §1.
**Depends on:** 12 (checklist engine), 06, 10.

## What we build
- **Tables:** `setup_step_library` (key, title, module, nav, done_rule), `setup_flows`, `setup_flow_versions`, `tenant_setup` (flow version, done steps, started, go-live requested, specialist).
- **Rules:**
  - required steps gate **Request go-live**,
  - tenants already in setup keep their flow version,
  - "stuck after N days" triggers a nudge (`notify`) and shows the *Stuck* flag.
- **Screens:**
  - designer: flows list (left), steps with reorder / required / remove / add from library (middle), live tenant preview (right), tenants in setup with progress, days, Nudge, Assign specialist (bottom),
  - tenant-side checklist follows the published flow,
  - after go-live it collapses to a "Setup complete" badge.

## How (in order)
Library from the step-12 registry → flows + versions + publish → tenant checklist reads the version → go-live request → stuck job + nudge → designer UI.

## Client demo
The Owner adds "Lab test catalogue" as a required Hospital step and publishes v3. A new hospital
sees it in its checklist; an existing one stays on v2. Moon is stuck for 5 days: press Nudge and
the Tenant Admin gets a WhatsApp message.

## Done when
- [ ] Publishing never changes the checklist of a hospital already in setup.
- [ ] Every "done" rule is automatic and tested.

## Notes / decisions
