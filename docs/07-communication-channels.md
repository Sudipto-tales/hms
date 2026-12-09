# 07 — Communication Channels & Credentials

Per-tenant messaging is configured by the **SaaS admin at tenant creation**
(and editable later). The admin:

1. Picks **which channel** (Email / SMS / WhatsApp / …) serves **which purpose**
   (OTP, appointment notifications, reports, marketing).
2. Picks a **provider** for each channel in use.
3. Enters that provider's **credentials** — all on **one page** whose fields
   change based on the selections.

## The model: Purpose → Channel → Provider → Credentials

```
PURPOSE                  CHANNEL        PROVIDER            CREDENTIALS
(what the message is)    (how it goes)  (who delivers it)   (how we auth)
──────────────────────   ────────────   ─────────────────   ─────────────────
OTP / Auth            →  SMS         →  MSG91            →  { auth_key, sender_id }
Appointment notif.    →  WhatsApp    →  Meta Cloud API   →  { phone_id, token, waba_id }
Reports               →  Email       →  Amazon SES       →  { region, access_key, secret }
Marketing             →  WhatsApp    →  Gupshup          →  { api_key, app_name }
```

Four moving parts:

- **Purpose** — a message category the system sends (below).
- **Channel** — the medium: `email | sms | whatsapp` (push/voice later).
- **Provider** — the gateway for a channel (each needs different credentials).
- **Credentials** — the secrets for that provider, stored **encrypted**.

## 1. Purposes (message categories)

The SaaS admin routes each purpose to a channel. Starter set:

| Purpose | Typical channel | Notes |
|---------|-----------------|-------|
| **OTP / Auth** | SMS or WhatsApp | Must be fast + reliable; often a dedicated transactional route. |
| **Appointment notifications** | WhatsApp / SMS | Booking confirmation, reminder, reschedule, cancellation. |
| **Reports** | Email | Daily collection report, lab report delivery, statements (attachments). |
| **Billing / receipts** | Email / WhatsApp | Invoice + payment receipt. |
| **Marketing / promotional** | WhatsApp / Email | Consent-gated; separate route (keeps promo off the transactional sender). |
| **Critical alerts** | SMS | Low-stock, system alerts to staff. |

> Why separate transactional vs marketing routes: deliverability and compliance.
> Mixing promos into your OTP sender gets it throttled/blocked. Keep OTP and
> marketing on different senders even on the same provider.

## 2. Provider catalog (platform-defined)

A **catalog** lists supported providers per channel and **declares what
credential fields each needs** — this drives the dynamic form. Examples:

| Channel | Provider | Required credential fields |
|---------|----------|----------------------------|
| Email | **SMTP** | host, port, username, password, from_email, from_name |
| Email | **Amazon SES** | region, access_key_id, secret_access_key, from_email |
| Email | **SendGrid** | api_key, from_email, from_name |
| SMS | **MSG91** | auth_key, sender_id, route |
| SMS | **Twilio** | account_sid, auth_token, from_number |
| WhatsApp | **Meta Cloud API** | phone_number_id, access_token, waba_id |
| WhatsApp | **Gupshup** | api_key, app_name, source_number |
| WhatsApp | **Twilio** | account_sid, auth_token, from_number |

Adding a new provider = adding a catalog entry with its field schema; the config
page then renders it automatically — **no UI code change**.

## 3. The single configuration page (dynamic form)

One page at tenant creation (re-openable in tenant settings). Flow:

1. **Enable channels** — toggle which channels this tenant uses
   (Email ✓, SMS ✓, WhatsApp ✓).
2. **Pick a provider** per enabled channel.
3. The page **renders exactly the credential fields** that provider's catalog
   entry declares (SES shows region/keys; SMTP shows host/port/user/pass).
4. **Route purposes** — for each purpose, choose a channel (and, if a channel
   has more than one configured sender, which sender/route).
5. **Test** — a *Send test* button per channel validates credentials with a
   real test message before saving.
6. **Save** — credentials are encrypted and the routing matrix is stored.

```
┌─ Channel Setup — Sun Hospital ─────────────────────────────┐
│ ☑ Email      Provider: [Amazon SES ▼]                      │
│    region [ap-south-1]  access_key […]  secret […]         │
│    from_email [no-reply@sunhospital.com]      [Send test]  │
│ ☑ SMS        Provider: [MSG91 ▼]                           │
│    auth_key […]  sender_id [SUNHOS]  route [transactional] │
│ ☑ WhatsApp   Provider: [Meta Cloud API ▼]                  │
│    phone_number_id […]  access_token […]  waba_id […]      │
│                                                            │
│ Route purposes:                                            │
│   OTP / Auth .............. [SMS ▼]                         │
│   Appointment notif. ...... [WhatsApp ▼]                   │
│   Reports ................. [Email ▼]                      │
│   Marketing ............... [WhatsApp ▼]                   │
│                                              [ Save ]      │
└────────────────────────────────────────────────────────────┘
```

## 4. Data model

### ChannelProvider `[P]` (catalog)
`channel` (email|sms|whatsapp), `key` (ses|msg91|meta_cloud…),
`display_name`, `credential_schema` (JSON: field name, label, type,
required, secret?). Platform-defined; drives the dynamic form.

### TenantChannelCredential `[T]`
`tenant_id`, `channel`, `provider_key`, `label` (e.g. "transactional",
"marketing"), `credentials` (**encrypted JSON**), `sender_identity`,
`status` (unverified | verified | failing), `last_tested_at`.
(A tenant may have >1 per channel — e.g. a transactional and a marketing
WhatsApp sender.)

### TenantPurposeRouting `[T]`
`tenant_id`, `purpose` (otp | appointment | report | marketing | billing |
alert), `channel`, `credential_id` (which configured sender),
`fallback_channel_id?`.

## 5. How a message is sent at runtime

```
App wants to send {purpose=appointment, to=patient} 
  → look up TenantPurposeRouting[tenant, appointment]  → channel=WhatsApp, cred=X
  → load + decrypt TenantChannelCredential X
  → provider adapter (Meta Cloud API) sends it
  → on failure → try fallback channel if configured
  → write NotificationLog (purpose, channel, provider, status, cost?)
```

A **provider adapter** per provider implements one interface
(`Send(message) → result`). The app code never knows which provider is behind a
channel — swapping MSG91 for Twilio is a config change, not a code change.

## 6. Security & operational rules (DPDP-aware)

- **Encrypt credentials at rest** (separate key; consider a secrets manager /
  envelope encryption). Never return secrets to the browser after save — show
  masked (`••••1234`) with a *Replace* action.
- **Test before trust** — require a successful test send to mark a channel
  `verified`; warn if a tenant goes live with unverified channels.
- **Per-tenant isolation** — one tenant's credentials are never usable by
  another (tenant-scoped + RLS).
- **Marketing consent** — marketing routes only message patients who opted in;
  honor opt-out. (DPDP + WhatsApp policy.)
- **Transactional vs marketing separation** to protect OTP deliverability.
- **Audit** credential changes (who set/changed a provider, when) — but never
  log the secret values themselves.
- **Rotation** — allow replacing credentials without downtime; mark old
  `status=failing` if sends start bouncing.

## 7. Platform default vs BYO (bring-your-own) — a choice

Two supply models, both supported by the same structure:

- **BYO credentials (default here):** the hospital/SaaS admin enters the
  tenant's own provider accounts. Costs and sender identity belong to the
  tenant. Best for brand + billing clarity.
- **Platform-shared:** small tenants use *your* pooled provider credentials
  (you resell messaging). Set at plan level; the tenant routing just points at a
  platform-owned credential. Useful for a cheap starter plan.

Decide per **plan**: a Starter plan might use platform-shared SMS; a Pro plan
requires BYO.
