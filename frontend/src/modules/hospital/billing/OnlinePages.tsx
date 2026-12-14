import { useQueryClient } from '@tanstack/react-query'
import { CircleCheck, CircleX, Copy, Download, FlaskConical, Info, Link2, MessageCircle, Plug, PlugZap, Power, Radio, RefreshCw, Settings2, Star, XCircle } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { qrSvg } from '../../../lib/qr.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note, Table, Tile } from '../../../ui/display.tsx'
import { Field, Segmented } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { LINK_TONE, sheetCsv, useGateways, useLinks, useSheet, waLink, type Gateway, type PayLink, type Provider } from './online.ts'

function Shell({ title, sub, perm, children }: { title: string; sub: string; perm: string; children: React.ReactNode }) {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('online.payments')], [title]]
  return <Page title={title} sub={sub} crumbs={crumbs}>{can(me, perm) ? children : <div className={CARD}><NoAccess /></div>}</Page>
}

/** demo pages-admin renderGateways: v1 connects Razorpay; the others are shown as coming later. */
export function GatewaysPage() {
  const { t } = useTranslation()
  return <Shell title={t('online.gateways')} sub={t('online.gatewaysSub')} perm="settings:manage"><Gateways /></Shell>
}

const LATER = ['cashfree', 'payu', 'phonepe']

function Gateways() {
  const { t } = useTranslation()
  const q = useGateways()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [edit, setEdit] = useState<Provider | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const gws = q.data.gateways, on = gws.filter((g) => g.enabled)
  const act = (g: Gateway, what: 'default' | 'off') => void submit.run(async () => {
    await hospital.post(`/billing/gateways/${g.provider}/${what}`, {})
    await qc.invalidateQueries({ queryKey: ['gateways'] })
    toast(t(what === 'default' ? 'online.madeDefault' : 'online.turnedOff'), t(`online.p.${g.provider}.name`), 'teal', what === 'default' ? Star : Power)
  })
  const card = (p: Provider) => {
    const g = gws.find((x) => x.provider === p), conn = !!g?.enabled
    return (
      <article key={p} className={`${CARD} flex flex-col p-5 ${g?.isDefault ? 'ring-2 ring-teal-500/40' : ''}`}>
        <div className="flex items-start gap-3"><span className="grid h-10 w-10 shrink-0 place-items-center rounded-xl bg-sky-50 text-xs font-bold text-sky-700 dark:bg-sky-500/10 dark:text-sky-300">{t(`online.p.${p}.short`)}</span>
          <div className="min-w-0 flex-1"><div className="flex flex-wrap items-center gap-1.5"><p className="font-semibold text-slate-900 dark:text-white">{t(`online.p.${p}.name`)}</p>{g?.isDefault && <Badge tone="teal" icon={Star}>{t('online.default')}</Badge>}</div>
            <p className="mt-0.5 text-xs leading-relaxed text-slate-500 dark:text-slate-400">{t(`online.p.${p}.desc`)}</p></div></div>
        <div className="mt-4 flex flex-wrap items-center gap-1.5">{conn ? <Badge tone={g.mode === 'live' ? 'emerald' : 'amber'} icon={g.mode === 'live' ? CircleCheck : FlaskConical}>{t(g.mode === 'live' ? 'online.connectedLive' : 'online.connectedTest')}</Badge> : <Badge tone="slate" icon={Plug}>{t('online.notConnected')}</Badge>}</div>
        {conn && <dl className="mt-4 space-y-1.5 rounded-xl bg-slate-50 p-3 text-xs dark:bg-slate-800/60">
          <div className="flex justify-between gap-2"><dt className="text-slate-500">{t('online.keyId')}</dt><dd className="truncate font-mono">{g.keyHint}…</dd></div>
          <div className="flex justify-between gap-2"><dt className="text-slate-500">{t('online.lastWebhook')}</dt><dd className="truncate">{g.lastEventAt ? `${g.lastEvent} · ${fmtDateTime(g.lastEventAt)}` : '—'}</dd></div></dl>}
        <div className="mt-auto flex flex-wrap gap-2 pt-4">{conn
          ? <><Button size="h-9 px-3 flex-1" icon={Settings2} onClick={() => setEdit(p)}>{t('online.configure')}</Button>
            {!g.isDefault && <Button kind="soft" size="h-9 px-3" icon={Star} disabled={submit.busy} onClick={() => act(g, 'default')}>{t('online.makeDefault')}</Button>}
            <IconButton icon={Power} label={t('online.turnOff')} onClick={() => act(g, 'off')} /></>
          : <Button kind="primary" size="h-9 px-3 flex-1" icon={Plug} onClick={() => setEdit(p)}>{t('online.connect', { name: t(`online.p.${p}.name`) })}</Button>}</div>
      </article>
    )
  }
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={PlugZap} tone="teal" label={t('online.tiles.connected')} value={on.length} />
        <Tile icon={Radio} tone="emerald" label={t('online.tiles.live')} value={on.filter((g) => g.mode === 'live').length} />
      </div>
      {!on.length && <Note tone="amber" icon={Plug}>{t('online.noneYet')}</Note>}
      {submit.error && <Note tone="rose" icon={CircleX}>{submit.error}</Note>}
      <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">
        {q.data.providers.map(card)}
        {LATER.map((k) => (
          <article key={k} className={`${CARD} flex flex-col p-5 opacity-70`}>
            <p className="font-semibold text-slate-900 dark:text-white">{t(`online.later.${k as 'cashfree'}`)}</p>
            <p className="mt-1 text-xs text-slate-500">{t('online.comingLater')}</p>
          </article>
        ))}
      </div>
      {edit && <GatewayDialog provider={edit} old={gws.find((g) => g.provider === edit)} onClose={() => setEdit(null)} />}
    </div>
  )
}

/** demo openGatewayConfig. Secrets are write-only: the screen never sees saved ones. */
function GatewayDialog({ provider, old, onClose }: { provider: Provider; old?: Gateway; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [mode, setMode] = useState<'test' | 'live'>(old?.mode ?? 'test')
  const [keyId, setKeyId] = useState('')
  const [secret, setSecret] = useState('')
  const [hook, setHook] = useState('')
  const send = () => {
    const bad: Record<string, string> = {}
    if (!keyId.trim()) bad.keyId = t('common.required')
    if (!old && !secret) bad.keySecret = t('common.required')
    if (!old && !hook) bad.webhookSecret = t('common.required')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await hospital.put(`/billing/gateways/${provider}`, { mode, keyId: keyId.trim(), keySecret: secret, webhookSecret: hook })
      await qc.invalidateQueries({ queryKey: ['gateways'] })
      toast(t('online.saved'), t(`online.p.${provider}.name`), 'emerald', CircleCheck)
      onClose()
    })
  }
  return (
    <Modal title={t('online.connect', { name: t(`online.p.${provider}.name`) })} sub={t('online.connectSub')} icon={PlugZap} ok={t('online.testSave')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="mb-4"><Segmented label={t('online.mode')} value={mode} onChange={setMode} options={[['test', t('online.test')], ['live', t('online.live')]]} /></div>
      <div className="grid gap-4">
        <Field label={t('online.keyId')} required mono maxLength={60} autoComplete="off" placeholder={old ? `${old.keyHint}…` : 'rzp_test_…'} value={keyId} onChange={(e) => setKeyId(e.target.value)} error={submit.fields.keyId} />
        <Field label={t('online.keySecret')} required={!old} mono type="password" maxLength={120} autoComplete="new-password" placeholder={old ? t('online.keepSaved') : ''} value={secret} onChange={(e) => setSecret(e.target.value)} error={submit.fields.keySecret} />
        <Field label={t('online.webhookSecret')} required={!old} mono type="password" maxLength={120} autoComplete="new-password" placeholder={old ? t('online.keepSaved') : ''} value={hook} onChange={(e) => setHook(e.target.value)} error={submit.fields.webhookSecret} />
      </div>
      {old && <div className="mt-4"><Note tone="sky" icon={Info}>{t('online.webhookAt')} <span className="break-all font-mono text-xs">{old.webhookUrl}</span> · {t('online.webhookEvent')}</Note></div>}
      {!old && <div className="mt-4"><Note tone="sky" icon={Info}>{t('online.webhookAfter')}</Note></div>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo pages-admin renderLinks. */
export function LinksPage() {
  const { t } = useTranslation()
  return <Shell title={t('online.links')} sub={t('online.linksSub')} perm="payment:collect"><Links /></Shell>
}

type LSeg = 'all' | 'pending' | 'paid' | 'expired'

function Links() {
  const { t } = useTranslation()
  const q = useLinks()
  const gw = useGateways()
  const [seg, setSeg] = useState<LSeg>('all')
  const [open, setOpen] = useState<PayLink | null>(null)
  if (!q.data || !gw.data) return <div className={CARD}>{q.isError || gw.isError ? <Failed onRetry={() => { void q.refetch(); void gw.refetch() }} /> : <Loading />}</div>
  const links = q.data.links
  if (!gw.data.gateways.some((g) => g.enabled) && !links.length) return <div className={`fade-in ${CARD}`}><Empty icon={Link2} title={t('online.noGatewayTitle')} text={t('online.noGatewayText')} /></div>
  const n = (s: LSeg) => links.filter((l) => l.status === s).length
  const rows = links.filter((l) => seg === 'all' || l.status === seg)
  const paid = links.filter((l) => l.status === 'paid'), pend = links.filter((l) => l.status === 'pending')
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={Link2} tone="teal" label={t('online.tiles.sent')} value={links.length} />
        <Tile icon={CircleCheck} tone="emerald" label={t('online.tiles.collected')} value={inr(paid.reduce((s, l) => s + l.amountPaise, 0))} />
        <Tile icon={FlaskConical} tone="amber" label={t('online.tiles.awaiting')} value={inr(pend.reduce((s, l) => s + l.amountPaise, 0))} sub={t('online.tiles.links', { count: pend.length })} />
      </div>
      <div className={`${CARD} min-w-0`}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <Segmented label={t('online.links')} value={seg} onChange={setSeg} options={[['all', `${t('bills.all')} ${links.length}`], ...(['pending', 'paid', 'expired'] as const).map((k): [LSeg, string] => [k, `${t(`online.st.${k}`)} ${n(k)}`])]} />
          <span className="flex-1" /><span className="text-xs text-slate-500">{t('online.createFromBill')}</span>
        </div>
        <Table rows={rows} rowKey={(l) => l.id} minWidth="820px" empty={t('online.noLinks')} columns={[
          { head: t('online.col.patient'), cell: (l) => <><p className="whitespace-nowrap font-medium text-slate-900 dark:text-white">{l.patient}</p><p className="font-mono text-[11px] text-slate-400">{l.phone ? `••••••${l.phone.slice(-4)}` : '—'}</p></> },
          { head: t('online.col.for'), cell: (l) => <><p>{l.purpose}</p><p className="font-mono text-[11px] text-slate-400">{l.billNumber}</p></> },
          { head: t('online.col.amount'), right: true, cell: (l) => <span className="font-semibold tabular-nums">{inr(l.amountPaise)}</span> },
          { head: t('online.col.kind'), cell: (l) => t(`online.kind.${l.kind}`) },
          { head: t('online.col.status'), cell: (l) => <Badge tone={LINK_TONE[l.status]}>{t(`online.st.${l.status}`)}</Badge> },
          { head: '', right: true, cell: (l) => <Button kind="soft" size="h-8 px-3" onClick={() => setOpen(l)}>{t('online.open')}</Button> },
        ]} />
      </div>
      {open && <LinkView link={open} onClose={() => setOpen(null)} />}
    </div>
  )
}

/** demo openLink / qrModal: the QR, copy, share on WhatsApp from this phone, cancel. */
export function LinkView({ link, onClose }: { link: PayLink; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const links = useLinks(link.billId)
  const live = links.data?.links.find((l) => l.id === link.id) ?? link
  const cancel = () => void submit.run(async () => {
    await hospital.post(`/billing/links/${link.id}/cancel`, {})
    await qc.invalidateQueries({ queryKey: ['bills'] })
    toast(t('online.cancelled'), live.billNumber, 'slate', XCircle)
    onClose()
  })
  const msg = t('online.waText', { patient: live.patient, amount: inr(live.amountPaise), bill: live.billNumber, url: live.url })
  const foot = (
    <div className="flex flex-wrap justify-end gap-2">
      {live.status === 'pending' && <Button kind="ghost" icon={XCircle} disabled={submit.busy} onClick={cancel}>{t('online.cancel')}</Button>}
      {live.status === 'pending' && <Button icon={RefreshCw} disabled={links.isFetching} onClick={() => { void links.refetch(); void qc.invalidateQueries({ queryKey: ['bills'] }) }}>{t('online.check')}</Button>}
      {live.status === 'pending' && <a className="inline-flex h-10 items-center gap-2 rounded-xl bg-emerald-600 px-4 text-sm font-semibold text-white hover:bg-emerald-700" href={waLink(live.phone, msg)} target="_blank" rel="noreferrer noopener"><MessageCircle className="h-4 w-4" />{t('online.whatsapp')}</a>}
    </div>
  )
  return (
    <Modal title={t(live.kind === 'counter' ? 'online.counterQr' : 'online.linkTitle')} sub={`${live.billNumber} · ${live.patient} · ${inr(live.amountPaise)}`} icon={Link2} onClose={onClose} foot={foot}>
      {live.status === 'paid' ? <Note tone="emerald" icon={CircleCheck}>{t('online.paidAt', { at: fmtDateTime(live.paidAt!) })}</Note> : live.status === 'pending' ? (
        <>
          <div className="rounded-xl bg-slate-50 p-4 text-center dark:bg-slate-800/50">
            <div className="mx-auto mb-2 grid h-44 w-44 place-items-center rounded-lg bg-white p-2 ring-1 ring-slate-200 dark:ring-slate-700" role="img" aria-label={t('online.qr')} dangerouslySetInnerHTML={{ __html: qrSvg(live.url) }} />
            <p className="text-xs text-slate-500">{t('online.scan', { amount: inr(live.amountPaise) })}</p>
            {live.mode === 'test' && <p className="mt-1 text-xs font-semibold text-amber-600">{t('online.testMode')}</p>}
          </div>
          <div className="mt-4 flex items-center gap-2"><input readOnly value={live.url} aria-label={t('online.url')} className="adm-select min-w-0 flex-1 font-mono text-xs" />
            <Button icon={Copy} onClick={() => void navigator.clipboard.writeText(live.url).then(() => toast(t('online.copied'), '', 'teal', Copy))}>{t('online.copy')}</Button></div>
          <p className="mt-2 text-xs text-slate-500">{t('online.expires', { at: fmtDateTime(live.expiresAt) })}</p>
        </>
      ) : <Note tone="amber" icon={Info}>{t(`online.st.${live.status}`)}</Note>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** Create a link for part or all of a bill's due (demo openCreateLink, bill-only: advances wait for IPD). */
export function LinkDialog({ billId, billNumber, patient, phone, duePaise, kind, onDone, onClose }: {
  billId: string; billNumber: string; patient: string; phone: string; duePaise: number; kind: 'link' | 'counter'; onDone: (l: PayLink) => void; onClose: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [amount, setAmount] = useState(String(duePaise / 100))
  const [to, setTo] = useState(phone)
  const [purpose, setPurpose] = useState('')
  const [hours, setHours] = useState<'24' | '72' | '168'>('72')
  const send = () => {
    const paise = Math.round(Number(amount) * 100)
    const bad: Record<string, string> = {}
    if (!Number.isFinite(paise) || paise < 100) bad.amountPaise = t('cpay.err.amount')
    else if (paise > duePaise) bad.amountPaise = t('cpay.err.more', { due: inr(duePaise) })
    if (to && !/^[6-9]\d{9}$/.test(to)) bad.phone = t('online.err.phone')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const l = await hospital.post<PayLink>(`/bills/${billId}/links`, { key, kind, amountPaise: paise, purpose: purpose.trim(), phone: to, validHours: kind === 'counter' ? 0 : Number(hours) })
      await qc.invalidateQueries({ queryKey: ['bills'] })
      onDone(l)
    })
  }
  return (
    <Modal title={t(kind === 'counter' ? 'online.counterQr' : 'online.create')} sub={`${billNumber} · ${patient} · ${t('cpay.dueSub', { amount: inr(duePaise) })}`} icon={Link2} ok={t(kind === 'counter' ? 'online.showQr' : 'online.createOk')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('cpay.amount')} required inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} error={submit.fields.amountPaise} />
        {kind === 'link' && <Field label={t('online.phone')} type="tel" inputMode="numeric" maxLength={10} placeholder={t('online.phonePh')} value={to} onChange={(e) => setTo(e.target.value.replace(/\D/g, ''))} error={submit.fields.phone} />}
        {kind === 'link' && <Field label={t('online.purpose')} full maxLength={120} placeholder={t('online.purposePh', { bill: billNumber })} value={purpose} onChange={(e) => setPurpose(e.target.value)} error={submit.fields.purpose} />}
        {kind === 'link' && <div className="sm:col-span-2"><Segmented label={t('online.valid')} value={hours} onChange={setHours} options={[['24', t('online.h24')], ['72', t('online.h72')], ['168', t('online.h168')]]} /></div>}
      </div>
      {kind === 'counter' && <div className="mt-4"><Note tone="sky" icon={Info}>{t('online.counterInfo')}</Note></div>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** demo pages-admin renderSheet (transactions view). Settlements wait for the gateway's settlement API. */
export function SheetPage() {
  const { t } = useTranslation()
  return <Shell title={t('online.sheet')} sub={t('online.sheetSub')} perm="report:finance"><Sheet /></Shell>
}

const isoDay = (d: Date) => new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Kolkata' }).format(d)

function Sheet() {
  const { t } = useTranslation()
  const [range, setRange] = useState(() => { const now = new Date(); return { from: isoDay(new Date(now.getTime() - 29 * 864e5)), to: isoDay(now) } })
  const q = useSheet(range.from, range.to)
  const rows = q.data?.rows ?? []
  const sum = (k: 'amountPaise' | 'feePaise' | 'feeTaxPaise' | 'netPaise') => rows.reduce((s, r) => s + r[k], 0)
  const download = () => {
    const url = URL.createObjectURL(new Blob([sheetCsv(rows)], { type: 'text/csv' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `online-payments-${range.from}-${range.to}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={CircleCheck} tone="emerald" label={t('online.tiles.gross')} value={inr(sum('amountPaise'))} sub={t('online.tiles.count', { count: rows.length })} />
        <Tile icon={Settings2} tone="rose" label={t('online.tiles.fees')} value={inr(sum('feePaise') + sum('feeTaxPaise'))} />
        <Tile icon={PlugZap} tone="teal" label={t('online.tiles.net')} value={inr(sum('netPaise'))} />
      </div>
      <div className={`${CARD} min-w-0`}>
        <div className="flex flex-wrap items-end gap-3 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <div className="w-40"><Field label={t('online.from')} type="date" value={range.from} max={range.to} onChange={(e) => e.target.value && setRange({ ...range, from: e.target.value })} /></div>
          <div className="w-40"><Field label={t('online.to')} type="date" value={range.to} min={range.from} onChange={(e) => e.target.value && setRange({ ...range, to: e.target.value })} /></div>
          <span className="flex-1" />
          <Button icon={Download} disabled={!rows.length} onClick={download}>{t('online.csv')}</Button>
        </div>
        {!q.data ? (q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />) : (
          <Table rows={rows} rowKey={(r) => r.id} minWidth="1000px" empty={t('online.noRows')} columns={[
            { head: t('online.col.date'), cell: (r) => <span className="whitespace-nowrap">{fmtDateTime(r.at)}</span> },
            { head: t('online.col.receipt'), cell: (r) => <span className="font-mono text-xs font-semibold">{r.number}</span> },
            { head: t('online.col.patient'), cell: (r) => <><p className="font-medium text-slate-900 dark:text-white">{r.patient}</p><p className="font-mono text-[11px] text-slate-400">{r.billNumber}</p></> },
            { head: t('online.col.method'), cell: (r) => t(`cpay.methods.${r.method as 'upi'}`) },
            { head: t('online.col.gateway'), cell: (r) => <><p className="text-xs font-medium">{t(`online.p.${r.provider}.name`)}</p><p className="max-w-[150px] truncate font-mono text-[11px] text-slate-400">{r.reference}</p></> },
            { head: t('online.col.gross'), right: true, cell: (r) => <span className="font-semibold tabular-nums">{inr(r.amountPaise)}</span> },
            { head: t('online.col.fee'), right: true, cell: (r) => <span className="tabular-nums text-slate-500">{r.feePaise ? inr(r.feePaise) : '—'}</span> },
            { head: t('online.col.gst'), right: true, cell: (r) => <span className="tabular-nums text-slate-500">{r.feeTaxPaise ? inr(r.feeTaxPaise) : '—'}</span> },
            { head: t('online.col.net'), right: true, cell: (r) => <span className="font-semibold tabular-nums">{inr(r.netPaise)}</span> },
          ]} />
        )}
      </div>
    </div>
  )
}
