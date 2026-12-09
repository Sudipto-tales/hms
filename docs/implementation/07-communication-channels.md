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
- [ ] Secrets are never returned to the browser after saving, and never logged.
- [ ] Adding a provider = a catalogue row + an adapter, with no UI change.
- [ ] Each failing send retries 3 times with backoff, then uses the fallback.

## Notes / decisions
