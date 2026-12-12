# 07 — Communication channels: per-hospital email / SMS / WhatsApp (module P2)

## Purpose
This gives each hospital its own messaging providers and decides which message type goes through
which channel. Every later notification calls **one function**,
`notify.Send(ctx, purpose, to, template, data)`, and never needs to know whether the provider is
MSG91 or Twilio.

Design: [Doc 07](../07-communication-channels.md). The platform's own channel comes from step 02 (G8).

**Depends on:** 03 (tenants), 02 (crypto, mailer). It can be built in parallel with 04–06.

## What we build

### Migrations
| File | Tables |
|---|---|
| `000014_channels` | `channel_providers` (platform catalogue + credential_schema jsonb), `tenant_channel_credentials` (credentials encrypted with `internal/crypto`, status, last_tested_at), `tenant_purpose_routing`, `notification_templates`, `notification_log` (monthly partitions) |

### Go packages
| Package | Job |
|---|---|
| `internal/notify` | `Send()` → look up the routing → load and decrypt the credential → provider adapter → fall back to the backup channel on failure → write `notification_log`. Runs in the worker (Asynq job `notify:send`) with retries |
| `internal/notify/providers/*` | One adapter per provider, all with the same interface: `smtp`, `ses`, `sendgrid`, `msg91`, `twilio`, `meta_whatsapp`, `gupshup`. **v1: smtp + msg91 + meta_whatsapp**; the rest are added as catalogue entries + adapters |

### API
- Platform: `channel-providers` (the catalogue), `tenants/{id}/channels` (get with masked secrets, put, `test`), `tenants/{id}/routing`.
- App (Tenant Admin, read-only in v1): see channel status and the routing.

### Screens
- **Console:** the single dynamic page from Doc 07 §3. The fields come from `credential_schema`; each channel has a "Send test" button; saved secrets show masked with a Replace button.
- This page also becomes a step in the wizard (step 06 adds it once this step is done).

## How (in order)
1. Catalogue + schema-driven form (frontend renders fields from JSON).
2. Credential save → encrypt → mark `unverified`. "Send test" → a real send → mark `verified` or `failing`.
3. Routing matrix + `notify.Send` + worker job + log.
4. Fallback channel and retry with backoff.
5. Rules: marketing messages are sent only to opted-in recipients (the opt-in flag arrives with Patients in H1; stubbed until then), and the transactional and marketing senders are kept separate.

## Client demo
1. Set up Sun with SMTP email (Mailpit) and a WhatsApp sandbox. Press Send test on each.
2. Route "Appointment" to WhatsApp and "Reports" to email.
3. Trigger a test notification of each purpose and show `notification_log`.
4. Break the WhatsApp token: the channel turns `failing`, and the fallback sends by SMS or email.

## Done when
- [x] Secrets are never returned to the browser after saving, and never logged.
- [x] Adding a provider = a catalogue row + an adapter, with no UI change.
- [x] Each failing send retries 3 times with backoff, then uses the fallback.

## Notes / decisions
Plan in auto mode (2026-12-12), built in this order; tick as done:
- [x] Migration 000013_channels: `channel_providers` (global; seeded smtp, msg91, meta_whatsapp with credential_schema), `tenant_channels` (sealed secrets with `crypto.Box`, owner = channel id; non-secret fields in jsonb; masked last 4; status unverified|verified|failing; last_tested_at, last_error), `tenant_routing` (purpose → primary, fallback channel), `notification_templates` (tenant, key, channel, body, provider_ref, language), `notification_log` (partitioned by month on `at`, with a default partition; recipient masked; `data` erased once sent). All tenant tables RLS.
- [x] `internal/notify`: `Send(ctx, tenant, Message{Purpose, To, Template, Data, Consent})` writes a queued log row and enqueues `notify:send` {tenant, log id}. Worker: routing → decrypt → adapter; Asynq MaxRetry 3 with backoff; on the last failure, the fallback channel; channel marked failing. Marketing refused without consent; marketing may not use the OTP sender.
- [x] Adapters (`internal/notify/providers.go`, same package): smtp (refuses private/loopback hosts outside local), msg91 (`POST control.msg91.com/api/v5/flow`, header authkey), meta_whatsapp (`POST graph.facebook.com/v21.0/{phone_number_id}/messages`, Bearer). Base URLs settable for tests (httptest fakes).
- [x] Console API: `GET /channel-providers`; `GET/POST /tenants/{id}/channels`, `PUT/DELETE /tenants/{id}/channels/{cid}` (blank secret = keep; Again), `POST …/{cid}/test`; `GET/PUT /tenants/{id}/routing`; `GET/POST/PUT/DELETE /tenants/{id}/templates`; `GET /tenants/{id}/messages`; `POST /tenants/{id}/messages/sample` (a purpose through the real path). Permission `channels:manage` (owner, support); viewers read.
- [x] Hospital API (read-only): `GET /app/channels` (status + routing, no secrets).
- [x] Console screen: hospital page tab "Channels" (cards per channel, dynamic form from schema, Send test, routing table, templates, recent messages). Not a wizard step: the wizard would have to hold secrets before the hospital exists.
- [x] Tests per Doc 14 §2.1; secrets never in any response or log (test scans responses and captured log output).

Built 2026-12-12. Read before sending anything to a hospital's patients or staff:
- Call `notify.Service.Send(ctx, tenantID, notify.Message{Purpose, Template, Email, Phone, Data, Consent})`. It returns at once; `ErrNoRoute` means the hospital hasn't set a channel for that purpose.
- A template is per hospital, by key and channel; `{{name}}` fills from Data. SMS and WhatsApp templates must be marked approved.
- Hospital sign-in codes and invites still use the platform's own mailer (G8). Moving them to the hospital's channels is a later decision.
- The hospital app's read-only Channels screen waits for Settings (12); its API (`GET /app/channels`) exists.
