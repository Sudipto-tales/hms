import { useQueryClient } from '@tanstack/react-query'
import { CircleCheck, CircleX, FileText, Mail, MessageCircle, MessageSquare, Pencil, Plus, Save, Send, Settings2, ShieldAlert, Trash2, TriangleAlert, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note } from '../../../ui/display.tsx'
import { Field, Select, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Empty, Failed, Loading } from '../../../ui/states.tsx'
import { CARD, TONES, type Tone } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'
import { KINDS, PURPOSES, useChannels, useProviders, useSent, variables, type Channel, type ChannelKind, type Provider, type Route, type Template } from './channels.ts'

const LOOK: Record<ChannelKind, [Tone, LucideIcon]> = { email: ['sky', Mail], sms: ['violet', MessageSquare], whatsapp: ['emerald', MessageCircle] }
const STATUS: Record<Channel['status'], Tone> = { verified: 'emerald', unverified: 'slate', failing: 'rose' }
const fmtTime = (iso: string) => new Date(iso).toLocaleString('en-IN', { day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' })

type Open = { what: 'channel'; kind: ChannelKind; channel?: Channel } | { what: 'test'; channel: Channel } | { what: 'template'; template?: Template } | { what: 'sample' } | null

export function Channels({ id }: { id: string }) {
  const { t } = useTranslation()
  const manage = useCan('channels:manage')
  const queries = useQueryClient()
  const setup = useChannels(id)
  const providers = useProviders()
  const [open, setOpen] = useState<Open>(null)
  const reload = () => queries.invalidateQueries({ queryKey: ['channels', id] })
  const remove = useSubmit()

  if (!setup.data || !providers.data) {
    const failed = setup.isError || providers.isError
    return <div className={CARD}>{failed ? <Failed onRetry={() => { void setup.refetch(); void providers.refetch() }} /> : <Loading />}</div>
  }
  const { channels, routes, templates } = setup.data
  const name = (key: string) => providers.data.find((p) => p.key === key)?.name ?? key

  return (
    <div className="space-y-5">
      <div className="grid gap-4 md:grid-cols-3">
        {KINDS.map((kind) => {
          const [tone, Icon] = LOOK[kind]
          const mine = channels.filter((c) => c.channel === kind)
          return (
            <article key={kind} className={`${CARD} p-5`} aria-label={t(`channels.kind.${kind}`)}>
              <div className="flex items-start gap-3">
                <span className={`grid h-11 w-11 place-items-center rounded-xl ${TONES[tone]}`}><Icon className="h-5 w-5" /></span>
                <div className="min-w-0 flex-1"><h3 className="font-semibold">{t(`channels.kind.${kind}`)}</h3><p className="text-xs text-slate-500">{t('channels.senders', { count: mine.length })}</p></div>
                {manage && <IconButton icon={Plus} label={t('channels.add', { kind: t(`channels.kind.${kind}`) })} onClick={() => setOpen({ what: 'channel', kind })} />}
              </div>
              <ul className="mt-4 space-y-3">
                {mine.map((c) => (
                  <li key={c.id} className="rounded-xl border border-slate-200 p-3 text-sm dark:border-slate-700">
                    <div className="flex items-center gap-2"><p className="min-w-0 flex-1 truncate font-medium">{c.label}</p><Badge tone={STATUS[c.status]} icon={c.status === 'verified' ? CircleCheck : c.status === 'failing' ? CircleX : undefined}>{t(`channels.status.${c.status}`)}</Badge></div>
                    <p className="mt-1 text-xs text-slate-500">{name(c.provider)}{Object.entries(c.secrets).map(([k, v]) => <span key={k} className="ml-2 font-mono">{v}</span>)}</p>
                    {c.lastError && <p className="mt-1 break-words text-xs text-rose-600 dark:text-rose-400">{c.lastError}</p>}
                    {manage && (
                      <div className="mt-3 flex gap-2">
                        <Button size="h-8 px-3" className="flex-1" icon={Settings2} onClick={() => setOpen({ what: 'channel', kind, channel: c })}>{t('channels.configure')}</Button>
                        <Button size="h-8 px-3" className="flex-1" icon={Send} onClick={() => setOpen({ what: 'test', channel: c })}>{t('channels.test')}</Button>
                        <IconButton icon={Trash2} label={t('channels.remove', { label: c.label })} disabled={remove.busy} onClick={() => void remove.run(async () => { await platform.del(`/tenants/${id}/channels/${c.id}`); await reload() })} />
                      </div>
                    )}
                  </li>
                ))}
                {!mine.length && <li className="text-sm text-slate-500">{t('channels.none')}</li>}
              </ul>
            </article>
          )
        })}
      </div>
      {remove.error && <Note tone="rose" icon={CircleX}>{remove.error}</Note>}
      <Routing key={JSON.stringify(routes)} id={id} channels={channels} routes={routes} manage={manage} name={name} />
      <section className={CARD}>
        <CardHead title={t('channels.templates')} sub={t('channels.templatesText')} right={manage && <Button icon={Plus} onClick={() => setOpen({ what: 'template' })}>{t('channels.newTemplate')}</Button>} />
        {!templates.length ? <Empty icon={FileText} title={t('channels.noTemplates')} /> : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {templates.map((x) => {
              const [tone, Icon] = LOOK[x.channel]
              return (
                <li key={x.id} className="flex flex-wrap items-center gap-3 px-5 py-3">
                  <span className={`grid h-8 w-8 place-items-center rounded-lg ${TONES[tone]}`}><Icon className="h-4 w-4" /></span>
                  <div className="min-w-[200px] flex-1"><p className="font-mono text-sm font-medium">{x.key}</p><p className="truncate text-xs text-slate-500">{x.body}</p></div>
                  <Badge tone={x.approved ? 'emerald' : 'amber'}>{t(x.approved ? 'channels.approved' : 'channels.pending')}</Badge>
                  {manage && <IconButton icon={Pencil} label={t('channels.editTemplate', { key: x.key })} onClick={() => setOpen({ what: 'template', template: x })} />}
                </li>
              )
            })}
          </ul>
        )}
      </section>
      <Recent id={id} manage={manage} onSample={() => setOpen({ what: 'sample' })} />
      {open?.what === 'channel' && <ChannelDialog id={id} kind={open.kind} channel={open.channel} providers={providers.data.filter((p) => p.channel === open.kind)} onClose={() => setOpen(null)} />}
      {open?.what === 'test' && <TestDialog id={id} channel={open.channel} onClose={() => setOpen(null)} />}
      {open?.what === 'template' && <TemplateDialog id={id} template={open.template} onClose={() => setOpen(null)} />}
      {open?.what === 'sample' && <SampleDialog id={id} templates={templates} onClose={() => setOpen(null)} />}
    </div>
  )
}

function Routing({ id, channels, routes, manage, name }: { id: string; channels: Channel[]; routes: Route[]; manage: boolean; name: (key: string) => string }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [draft, setDraft] = useState<Record<string, Route>>(() => Object.fromEntries(PURPOSES.map((p) => [p, routes.find((r) => r.purpose === p) ?? { purpose: p, primary: '', fallback: '' }])))
  const options: [string, string][] = channels.map((c) => [c.id, `${t(`channels.kind.${c.channel}`)} · ${c.label} (${name(c.provider)})`])
  const set = (p: string, k: 'primary' | 'fallback', v: string) => setDraft({ ...draft, [p]: { ...draft[p], [k]: v, ...(k === 'primary' && !v ? { fallback: '' } : {}) } })

  const save = () => void submit.run(async () => {
    await platform.put(`/tenants/${id}/routing`, { routes: Object.values(draft).filter((r) => r.primary) })
    toast(t('channels.routingSaved'), '', 'sky', Send)
    await queries.invalidateQueries({ queryKey: ['channels', id] })
  })

  return (
    <section className={CARD}>
      <CardHead title={t('channels.routing')} sub={t('channels.routingText')} right={manage && <Button kind="primary" icon={Save} disabled={submit.busy} onClick={save}>{t('channels.saveRouting')}</Button>} />
      <div className="thin-scroll overflow-x-auto">
        <table className="w-full min-w-[640px] text-sm">
          <thead><tr className="text-left text-xs uppercase tracking-wider text-slate-500">{[t('channels.purpose'), t('channels.primary'), t('channels.fallback'), ''].map((h, i) => <th key={i} className="px-5 py-2 font-semibold">{h}</th>)}</tr></thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
            {PURPOSES.map((p) => (
              <tr key={p}>
                <td className="px-5 py-3"><p className="font-medium">{t(`channels.purposes.${p}`)}</p><p className="font-mono text-[11px] text-slate-400">{p}</p>{submit.fields[p] && <p className="text-xs font-medium text-rose-600 dark:text-rose-400">{submit.fields[p]}</p>}</td>
                {(['primary', 'fallback'] as const).map((k) => (
                  <td key={k} className="px-2 py-3">
                    <select aria-label={`${t(`channels.${k}`)}: ${t(`channels.purposes.${p}`)}`} className="field" disabled={!manage || (k === 'fallback' && !draft[p].primary)} value={draft[p][k]} onChange={(e) => set(p, k, e.target.value)}>
                      <option value="">{t(k === 'primary' ? 'channels.notSent' : 'channels.noFallback')}</option>
                      {options.filter(([v]) => k === 'primary' || v !== draft[p].primary).map(([v, l]) => <option key={v} value={v}>{l}</option>)}
                    </select>
                  </td>
                ))}
                <td className="pr-5 text-right">{p === 'marketing' && <Badge tone="amber" icon={ShieldAlert}>{t('channels.optIn')}</Badge>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {submit.error && <div className="p-5 pt-0"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </section>
  )
}

function Recent({ id, manage, onSample }: { id: string; manage: boolean; onSample: () => void }) {
  const { t } = useTranslation()
  const { data, isError, refetch } = useSent(id)
  return (
    <section className={CARD}>
      <CardHead title={t('channels.recent')} sub={t('channels.recentText')} right={manage && <Button icon={Send} onClick={onSample}>{t('channels.sample')}</Button>} />
      {!data ? (isError ? <Failed onRetry={() => void refetch()} /> : <Loading />) : !data.length ? <Empty icon={Send} title={t('channels.noRecent')} /> : (
        <ul className="divide-y divide-slate-100 dark:divide-slate-800">
          {data.map((m, i) => (
            <li key={i} className="flex flex-wrap items-center gap-3 px-5 py-3 text-sm">
              <Badge tone={m.status === 'sent' ? 'emerald' : m.status === 'failed' ? 'rose' : 'amber'}>{t(`channels.sent.${m.status}`)}</Badge>
              <div className="min-w-[200px] flex-1">
                <p><b>{t(`channels.purposes.${m.purpose}`)}</b> · <span className="font-mono text-xs">{m.template}</span> → {m.to}</p>
                <p className="text-xs text-slate-500">{m.channel && `${t(`channels.kind.${m.channel}`)} · ${m.label}`}{m.fallback && ` · ${t('channels.viaFallback')}`}{m.attempts > 1 && ` · ${t('channels.tries', { n: m.attempts })}`}</p>
                {m.error && <p className="break-words text-xs text-rose-600 dark:text-rose-400">{m.error}</p>}
              </div>
              <span className="whitespace-nowrap text-xs text-slate-400">{fmtTime(m.at)}</span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function ChannelDialog({ id, kind, channel, providers, onClose }: { id: string; kind: ChannelKind; channel?: Channel; providers: Provider[]; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [provider, setProvider] = useState(channel?.provider ?? providers[0]?.key ?? '')
  const [label, setLabel] = useState(channel?.label ?? t('channels.transactional'))
  const [fields, setFields] = useState<Record<string, string>>(channel?.settings ?? {})
  const p = providers.find((x) => x.key === provider)
  const keeps = channel?.provider === provider

  const send = () => {
    const bad: Record<string, string> = {}
    if (!label.trim()) bad.label = t('common.required')
    for (const f of p?.fields ?? []) if (f.required && !fields[f.key]?.trim() && !(f.secret && keeps && channel?.secrets[f.key])) bad[f.key] = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    const own = Object.fromEntries((p?.fields ?? []).map((f) => [f.key, fields[f.key] ?? '']))
    void submit.run(async () => {
      const body = { channel: kind, provider, label: label.trim(), fields: own }
      await (channel ? platform.put(`/tenants/${id}/channels/${channel.id}`, body) : platform.post(`/tenants/${id}/channels`, body))
      toast(t('channels.saved'), t('channels.savedText'), 'teal', Settings2)
      await queries.invalidateQueries({ queryKey: ['channels', id] })
      onClose()
    })
  }

  return (
    <Modal title={t(channel ? 'channels.configureTitle' : 'channels.addTitle', { kind: t(`channels.kind.${kind}`) })} icon={LOOK[kind][1]} tone={LOOK[kind][0]} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label={t('channels.provider')} required options={providers.map((x) => [x.key, x.name])} value={provider} onChange={(e) => { setProvider(e.target.value); setFields({}) }} error={submit.fields.provider} />
        <Field label={t('channels.label')} required maxLength={40} hint={t('channels.labelHint')} value={label} onChange={(e) => setLabel(e.target.value)} error={submit.fields.label} />
        {p?.fields.map((f) => (
          <Field
            key={`${provider}-${f.key}`} label={f.label} required={f.required && !(f.secret && keeps)} mono={f.secret || f.type === 'digits'} autoComplete="off" spellCheck={false}
            type={f.secret ? 'password' : f.type === 'email' ? 'email' : f.type === 'number' ? 'number' : 'text'} placeholder={f.secret && keeps ? t('channels.keep', { hint: channel?.secrets[f.key] ?? '' }) : f.hint}
            value={fields[f.key] ?? ''} onChange={(e) => setFields({ ...fields, [f.key]: e.target.value })} error={submit.fields[f.key]}
          />
        ))}
      </div>
      <div className="mt-4"><Note icon={ShieldAlert}>{t('channels.secretNote')}</Note></div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function TestDialog({ id, channel, onClose }: { id: string; channel: Channel; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const email = channel.channel === 'email'
  const [d, setD] = useState({ to: '', template: email ? '' : channel.channel === 'whatsapp' ? 'hello_world' : '', language: channel.channel === 'whatsapp' ? 'en_US' : 'en' })
  const [result, setResult] = useState<{ ok: boolean; error: string }>()

  const send = () => {
    if (!d.to.trim()) return submit.fail({ to: t('common.required') })
    if (!email && !d.template.trim()) return submit.fail({ template: t('common.required') })
    void submit.run(async () => {
      setResult(await platform.post<{ ok: boolean; error: string }>(`/tenants/${id}/channels/${channel.id}/test`, { to: d.to.trim(), template: d.template.trim(), language: d.language.trim() }))
      await queries.invalidateQueries({ queryKey: ['channels', id] })
    })
  }

  return (
    <Modal title={t('channels.testTitle', { label: channel.label })} icon={Send} tone={LOOK[channel.channel][0]} ok={t('channels.test')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4">
        <Field label={t(email ? 'channels.toEmail' : 'channels.toPhone')} required type={email ? 'email' : 'tel'} value={d.to} onChange={(e) => setD({ ...d, to: e.target.value })} error={submit.fields.to} />
        {!email && <div className="grid grid-cols-2 gap-4"><Field label={t('channels.ref')} required mono value={d.template} onChange={(e) => setD({ ...d, template: e.target.value })} error={submit.fields.template} hint={t('channels.refHint')} /><Field label={t('channels.language')} mono value={d.language} onChange={(e) => setD({ ...d, language: e.target.value })} error={submit.fields.language} /></div>}
        {result && <Note tone={result.ok ? 'emerald' : 'rose'} icon={result.ok ? CircleCheck : TriangleAlert}>{result.ok ? t('channels.testOk') : result.error}</Note>}
        {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      </div>
    </Modal>
  )
}

function TemplateDialog({ id, template, onClose }: { id: string; template?: Template; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [d, setD] = useState(template ?? { key: '', channel: 'whatsapp' as ChannelKind, subject: '', body: '', ref: '', language: 'en', approved: false })
  const text = (k: 'key' | 'subject' | 'body' | 'ref' | 'language') => ({ value: d[k], error: submit.fields[k], onChange: (e: { target: { value: string } }) => setD({ ...d, [k]: e.target.value }) })
  const email = d.channel === 'email'

  const send = () => {
    const bad: Record<string, string> = {}
    if (!/^[a-z][a-z0-9_]{1,49}$/.test(d.key.trim())) bad.key = t('channels.keyRule')
    if (!d.body.trim()) bad.body = t('common.required')
    if (email && !d.subject.trim()) bad.subject = t('common.required')
    if (!email && !d.ref.trim()) bad.ref = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const body = { key: d.key.trim(), channel: d.channel, subject: d.subject, body: d.body, ref: d.ref, language: d.language, approved: d.approved }
      await (template ? platform.put(`/tenants/${id}/templates/${template.id}`, body) : platform.post(`/tenants/${id}/templates`, body))
      await queries.invalidateQueries({ queryKey: ['channels', id] })
      onClose()
    })
  }

  return (
    <Modal title={t(template ? 'channels.editTemplateTitle' : 'channels.newTemplate')} icon={FileText} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('channels.key')} required mono maxLength={50} disabled={!!template} placeholder="appointment_booked" {...text('key')} />
        <Select label={t('channels.channel')} disabled={!!template} options={KINDS.map((k) => [k, t(`channels.kind.${k}`)])} value={d.channel} onChange={(e) => setD({ ...d, channel: e.target.value as ChannelKind })} error={submit.fields.channel} />
        {email ? <Field label={t('channels.subject')} required full maxLength={200} {...text('subject')} /> : <><Field label={t('channels.ref')} required mono maxLength={100} hint={t(d.channel === 'sms' ? 'channels.refSms' : 'channels.refHint')} {...text('ref')} /><Field label={t('channels.language')} mono maxLength={5} {...text('language')} /></>}
        <TextArea label={t('channels.body')} required full rows={4} maxLength={2000} hint={t('channels.bodyHint', { vars: variables(d.body).join(', ') || '—' })} {...text('body')} />
        {!email && <label className="flex items-center gap-2 text-sm font-medium sm:col-span-2"><input type="checkbox" className="h-4 w-4 accent-teal-600" checked={d.approved} onChange={(e) => setD({ ...d, approved: e.target.checked })} />{t('channels.isApproved')}</label>}
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function SampleDialog({ id, templates, onClose }: { id: string; templates: Template[]; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const keys = [...new Set(templates.map((x) => x.key))]
  const [d, setD] = useState({ purpose: 'appointment', template: keys[0] ?? '', email: '', phone: '' })

  const send = () => {
    if (!d.template) return submit.fail({ template: t('common.required') })
    if (!d.email.trim() && !d.phone.trim()) return submit.fail({ email: t('channels.oneAddress') })
    void submit.run(async () => {
      await platform.post(`/tenants/${id}/messages/sample`, { ...d, email: d.email.trim(), phone: d.phone.trim() })
      toast(t('channels.sampleQueued'), t('channels.sampleQueuedText'), 'sky', Send)
      await queries.invalidateQueries({ queryKey: ['sent', id] })
      onClose()
    })
  }

  return (
    <Modal title={t('channels.sample')} sub={t('channels.sampleText')} icon={Send} ok={t('channels.sampleSend')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label={t('channels.purpose')} options={PURPOSES.map((p) => [p, t(`channels.purposes.${p}`)])} value={d.purpose} onChange={(e) => setD({ ...d, purpose: e.target.value })} error={submit.fields.purpose} />
        <Select label={t('channels.template')} options={keys.length ? keys.map((k) => [k, k]) : [['', t('channels.noTemplates')]]} value={d.template} onChange={(e) => setD({ ...d, template: e.target.value })} error={submit.fields.template} />
        <Field label={t('channels.toEmail')} type="email" value={d.email} onChange={(e) => setD({ ...d, email: e.target.value })} error={submit.fields.email} />
        <Field label={t('channels.toPhone')} type="tel" value={d.phone} onChange={(e) => setD({ ...d, phone: e.target.value })} error={submit.fields.phone} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
