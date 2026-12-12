# 11 — Platform plan: gaps and contradictions

Review of Docs 01–10 and `implementation/` (2026-12-10). Each gap has a **proposal** and the
**step it blocks** (step numbers from [implementation/README](./implementation/README.md)).
When a gap is decided, write the decision into the original doc and tick it here.

Severity: **Blocker** = decide before that step starts · **During** = settle while building the
step · **Later** = safe to defer.

---

## A. Contradictions between docs

### G1 — Persona (support) access rules disagree · Blocker for step 09
- Doc 06 §1: session lasts 30–60 min (flow says 60) and the platform user acts **with the user's full permissions**.
- Doc 08 §8: session lasts **30 min**, **read-only by default**, "allow changes" is a separate tick, a reason is required.
- **Proposal:** Doc 08 wins (30 min, read-only default, reason required). Update Doc 06.

### G2 — How the API finds the tenant · Blocker for step 03
- Docs 01 §2 and 05 §1 say: read the `Host` header.
- Doc 10 §2.2 says: read the `Origin` header, because the API is on `api.hms.com`, so `Host` is always the same.
- **Proposal:** Doc 10 wins. Update Docs 01 and 05.

### G3 — API path prefix and cookie paths · Blocker for step 02
- The code mounts routes at `/api/healthz` and `/api/v1/...`.
- Doc 10 uses `/v1/platform/*`, `/v1/app/*` and cookie `Path=/v1/platform`.
- In local dev, Vite proxies `/api` (same origin). In production the API is on its own host (cross-origin).
- **Proposal:** use `/api/v1/platform/*` and `/api/v1/app/*` everywhere. Cookie paths become
  `/api/v1/platform` and `/api/v1/app`. Health check stays at `/api/healthz`. Update Doc 10.

### G4 — Tenant status has three vocabularies · Blocker for step 03
- Doc 06 §4: `active | suspended | blocked`.
- Doc 08 §4: `active | inactive` (deactivate with reason), plus delete with a 90-day purge.
- Subscription states (Doc 08 §6) are separate: `trial | active | due | grace | expired | archived`.
- **Proposal:** one tenant state machine, independent of subscription:
  `provisioning → setup → live → inactive (reason) → deleted (purge after 90 days)`.
  "Blocked" becomes a reason code on `inactive` (security / ToS), not a separate state.
  Whether a user can sign in = tenant state **and** subscription state (table in Doc 08 §4).

### G5 — Platform "Developer" role is missing from the role table · During step 10
- Doc 09 §2.6 gives a Developer role (system map, deployments).
- Doc 08 §3.1 lists only Owner, Finance, Support, Viewer.
- **Proposal:** add Developer to Doc 08 §3.1: no tenant or finance actions; system map and deployments only.

### G6 — Small version and region mismatches · During step 01
- Redis 7 (Docs 00, 04) vs Redis 8 (implementation 01). → **Redis 8**.
- Install commands download Go 1.25, but Go 1.27 was decided. → fix the commands.
- Doc 09 names production `ap-south-1` (an AWS region), but hosting is a Hostinger VPS. → write "India region VPS".
- Doc 01 §6 still says "confirm HIPAA / GDPR / DPDP". → DPDP is decided.

---

## B. Missing designs (needed for the platform build)

### G7 — Hospital (tenant) login is not designed · Blocker for step 04
Doc 10 fully designs **platform** login. For tenants only fragments exist (single session, the reset gate).
Still missing:
- Tenant Admin first login (invite link → set password → MFA?).
- Is MFA required for the Tenant Admin? For staff?
- Staff "forgot password" (Doc 06 mentions a self-service OTP only in passing).
- Lockout and rate limits.
- Idle timeout: 15 min suits the console, but may be too short for a nursing-station PC.
- Single session vs a shared reception PC used by several people.

**Proposal (updated 2026-12-10 to follow the demo, see [Doc 12 §2](./12-demo-design-review.md#2-sign-in-screens-indexhtml-verifyhtml)):**
- Staff: password only (a per-tenant setting can require a second check for staff too).
- Tenant Admin: a second check **on a new device and every 30 days** (trusted-device cookie). The admin picks one of:
  - QR scan → approve on the phone with an SMS OTP,
  - security question,
  - email OTP or WhatsApp OTP, followed by the arithmetic captcha.
- Staff self-reset by OTP to their registered phone or email.
- Idle timeout: per-tenant setting, default 30 min. Absolute timeout: 12 h.
- Single session for every account.

### G8 — The platform has no messaging channel of its own · Blocker for step 02
Doc 07 covers only **per-tenant** channels. The platform itself has to send:
- platform team invites and new-sign-in alerts,
- Tenant Admin invites,
- renewal reminders (15/7/3/1 days),
- payment receipts,
- the password-reset OTP.

The reset OTP must not depend on the tenant's own credentials: if those are broken, the admin
could never recover.

**Proposal:** a **platform channel** (one email provider, plus one SMS/WhatsApp provider later),
configured by environment variables. All platform → tenant messages use it. Local dev uses Mailpit.

### G9 — Encryption key management · Blocker for step 02
These are all encrypted, but the docs never say with what key, where it lives, or how it rotates:
`mfa_secret`, tenant channel credentials, bank and UPI details.

**Proposal:** envelope encryption.
- A master key comes from an env var / Docker secret, **never** stored in the database.
- Each record gets a data key, AES-GCM.
- Store `key_id` next to the ciphertext so the master key can be rotated.
- Back up the master key separately from the DB backups.

### G10 — Persona access hand-off is not designed · Blocker for step 09
A platform user is on `admin.hms.com`. The persona session must open `sun.hms.com` with a
**tenant-realm** session.

**Proposal:**
1. The console calls `POST /api/v1/platform/persona` (reason + re-auth).
2. The API returns a **one-time code** (TTL 60 s).
3. The console opens `https://sun.hms.com/persona?code=…`.
4. The tenant app exchanges the code at `POST /api/v1/app/persona/redeem`.
5. The API sets an `hms_ts` cookie flagged `persona=true, read_only=true`, with a 30-min TTL.
6. The banner comes from that flag.
7. Audit entries are written to both the platform and tenant audit logs.

### G11 — Platform invoicing rules are incomplete · Blocker for step 08
Missing:
- When an invoice is generated (proposal: 15 days before `renews_at`).
- Where the tenant's **GSTIN and state** are captured (needed to pick CGST+SGST vs IGST): proposal, in the wizard.
- The invoice number sequence per financial year (`HMS/26-27/00042` resets each April).
- Proration on upgrade.
- Credit note numbering.
- Add-on lines.
- The invoice PDF template.
- Rounding.

**Proposal:**
- No proration in v1: an upgrade bills the full difference for the rest of the current cycle, by days.
- Credit notes get their own sequence: `HMS/CN/26-27/0001`.

### G12 — Plan limits: how they are enforced and measured · During step 05
Plans limit branches, logins, storage (GB) and SKUs. Nothing says when usage is counted, or what
happens at the limit.

**Proposal:**
- Branches and logins: **hard block** on create, with an "upgrade or buy an add-on" message.
- Storage: measured nightly from object storage, with a warning at 90%. At 100%, uploads are blocked and reads are not.
- Usage is shown on Tenant details and on the tenant's Subscription page.

### G13 — Trial and sign-up · Blocker for step 06
"Trial" appears in the subscription lifecycle but is never defined. Doc 01 talks about "when a
hospital signs up", while everything else has the Platform Admin creating tenants.

**Proposal:**
- No self sign-up in v1; only the Platform Admin creates tenants.
- An optional trial is set in the wizard (default 14 days, on the chosen plan, no invoice).
- When the trial ends, the tenant moves to `due`.

### G14 — Maker–checker when there is only one Owner · During step 08
Payments over ₹50,000 need a second Owner or Finance member. At launch there may be only one person.

**Proposal:** a platform setting `maker_checker_enabled`. It can be turned on only when 2 or more
eligible members exist, and is on by default once they do. While it's off, a warning shows on the dashboard.

### G15 — File uploads are not designed · Blocker for step 06
Logos, favicons, login backgrounds and payment-proof screenshots/PDFs (later: scans and reports).

**Proposal:**
- S3-compatible bucket, private.
- Uploads go **through the API**, which checks type by content (not by extension) and size (logo 1 MB, proof 5 MB).
- Downloads use short-lived signed URLs.
- Object keys are prefixed `tenant/<id>/…`.
- Local dev uses MinIO in Compose (add it to implementation/01).

### G16 — Offboarding, export and DPDP rights · Later (before the first hospital leaves)
Doc 08 says "export offered → purged after 90 days" but defines neither the export nor the purge.
It also doesn't cover restoring **one** tenant from a shared database backup.

**Proposal:**
- Export = a ZIP of CSV per table plus files, made by a worker job.
- The purge job deletes by `tenant_id`, in dependency order.
- Single-tenant restore = restore the backup into a scratch DB and copy that tenant's rows across (a documented runbook).

### G17 — Audit log design · Blocker for step 02
Not yet settled:
- Two tables (platform vs tenant)?
- Retention period?
- Tamper evidence?
- Doc 01 says "every **read** of patient data", which is a large volume on a VPS.

**Proposal:**
- `platform_audit_log` and `tenant_audit_log`, insert-only (the DB role has no UPDATE/DELETE).
- Each row stores the hash of the previous row (hash chain), checked nightly.
- Reads of patient data are logged **per record opened**, not per list query.
- Retention: 7 years for clinical-access events, 3 years for the rest.
- Monthly partitions.

### G18 — Slug changes and tenant cache · During step 03
Can a slug be changed after go-live? The tenant cache in Redis must be cleared when a slug or
status changes. "Hospital not found" and "access suspended" pages need designing.

**Proposal:**
- Slug is editable only before go-live.
- Cache key `tenant:slug:<slug>`, TTL 60 s, deleted on any change.
- Two static pages in the tenant app.

### G19 — No support channel · Later
Tenants are told to "ask support" (theme changes, enabling consent), but no path exists.

**Proposal:** v1 = a "Contact HMS support" panel in the tenant app (email + WhatsApp number from
platform settings). A ticket system comes later.

### G20 — Terms and data-processing agreement acceptance · During step 06
Under DPDP the platform is a processor, so the Tenant Admin must accept the DPA and ToS.

**Proposal:** on first login the Tenant Admin accepts the current versions. Store `terms_acceptances`
(tenant, user, doc, version, at, ip). A new version asks again.

### G21 — Monitoring stack is too heavy for v1 · During step 12
Doc 09 plans OpenTelemetry + Prometheus + Tempo + Loki. That is about 1.5–2 GB RAM, against
about 3 GB of headroom on KVM 2.

**Proposal:**
- v1: structured JSON logs, `/api/healthz`, Uptime Kuma (or an external pinger), plus a nightly backup check.
- Add Prometheus when the System Map is built.

### G22 — No staging or demo-data plan · During step 01
Client demos need realistic, repeatable data, and there is one VPS.

**Proposal:**
- `make seed-demo` loads Sun and Moon hospitals with staff and patients.
- Staging = a second Compose project on the same VPS with a small DB, at `*.staging.hms.com`, until a second server exists.

### G23 — Reminder jobs and time zones · During step 08
Renewal reminders, grace-period banners and the reset backoff "day" all depend on time zone.

**Proposal:**
- Store every time in UTC.
- Store the tenant's time zone (default `Asia/Kolkata`).
- A daily Asynq cron at 09:00 tenant-local sends reminders.

### G24 — Live sign-out push · Later
On suspension, should open tabs drop at once (SSE) or on their next request?

**Proposal:** next request in v1. Add SSE with notifications later.

---

## D. Found in the demo review (details in [Doc 12 §6](./12-demo-design-review.md#6-where-the-demo-and-the-docs-disagree-new-gaps-also-in-doc-11-d))

| # | Gap | Proposal | Blocks |
|---|---|---|---|
| G25 | Tenant Admin second check (trusted device, QR to phone) not in the docs | Follow the demo (merged into G7) | 04 |
| G26 | Who edits communication channels: the demo says Tenant Admin, Doc 07 says Platform Admin | Both, with `channels:manage`, audited. **Done in 07:** platform edits; Tenant Admin reads (v1) | 07 |
| G27 | Patient payment gateways, payment links, counter QR, payment sheet: not designed | New part of step 17 | 17 |
| G28 | Auto-renew by card / e-mandate and proration in the demo | Later, with the platform gateway | 08 |
| G29 | Message credits | Later, only with platform-shared channels | — |
| G30 | KYC documents and bank penny-drop not designed | Step 12 (documents); penny-drop later | 12 |
| G31 | Demo keeps sessions 8 h | Platform 15 min idle; tenant 30 min idle / 12 h | 04 |
| G32 | AI assistant, media storage, languages | Later (step 24); i18n-ready strings now | 24 |
| G33 | One login per pharmacy vs one session per account | Counter account, one session still applies | 20 |
| G34 | Deployments screen shows an AWS region | Show the real host | 26 |
| G35 | The demo prints "Tax Invoice" for GST-exempt treatment and has a fixed 12% medicine rate | Tax per item from settings, never in code; document title follows the lines (tax invoice, bill of supply or both). **The hospital's accountant confirms** titles, rates, inpatient medicines and room rent | 17 |

## C. Deferred on purpose (not gaps)
Custom domains · dedicated-DB enterprise tier · payment gateway auto-verify · announcements ·
platform settings UI · setup-flow designer · system map, alerts and deployments · Clinic and
Medical Shop categories.

## Checklist

- [ ] G1 · [x] G2 · [ ] G3 · [x] G4 · [ ] G5 · [x] G6 · [x] G7 · [ ] G8
- [ ] G9 · [ ] G10 · [ ] G11 · [x] G12 · [x] G13 · [ ] G14 · [x] G15 · [ ] G16
- [ ] G17 · [x] G18 · [ ] G19 · [x] G20 · [ ] G21 · [ ] G22 · [ ] G23 · [ ] G24
- [x] G25 · [ ] G26 · [ ] G27 · [ ] G28 · [ ] G29 · [ ] G30 · [x] G31 · [ ] G32
- [ ] G33 · [ ] G34 · [ ] G35
