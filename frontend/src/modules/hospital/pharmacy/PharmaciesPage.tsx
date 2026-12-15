import { useQueryClient } from '@tanstack/react-query'
import { CircleCheck, CircleX, Info, KeyRound, Pause, PenLine, Play, Plus, ShoppingCart, Store, Wallet, IndianRupee, Undo2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { inr } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note, Table, Tile } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { refreshPharmacy, usePharmacies, type Pharmacy } from './pharmacy.ts'

const PAL = ['#059669', '#0284c7', '#7c3aed', '#d97706', '#e11d48', '#0d9488']

/** demo pages-pharmacy renderAdmin. */
export default function PharmaciesPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.pharmacies')]]
  if (!can(me, 'pharmacy:admin')) return <Page title={t('hshell.pharmacies')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.pharmacies')} sub={t('phadm.sub')} crumbs={crumbs}><Loaded /></Page>
}

type Dialog = { kind: 'add' } | { kind: 'edit'; p: Pharmacy } | { kind: 'pause'; p: Pharmacy }

function Loaded() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const nav = useNavigate()
  const q = usePharmacies()
  const [dialog, setDialog] = useState<Dialog | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const { pharmacies: ps } = q.data
  const total = ps.reduce((a, p) => a + p.monthPaise + p.monthChargedPaise, 0) || 1
  const resume = async (p: Pharmacy) => {
    try {
      await hospital.post(`/pharmacies/${p.id}/resume`, {})
      toast(t('phadm.resumed'), p.name, 'teal', Play)
      refreshPharmacy(qc)
    } catch {
      toast(t('common.serverError'), '', 'rose', CircleX)
    }
  }
  const open = (p: Pharmacy) => { localStorage.setItem('hms.pharmacy', p.id); void nav('/pharmacy') }
  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={Store} tone="emerald" label={t('phadm.tiles.pharmacies')} value={<>{ps.filter((p) => p.status === 'active').length}<span className="text-sm font-medium text-slate-400"> / {ps.length}</span></>} sub={t('phadm.active')} />
        <Tile icon={IndianRupee} tone="teal" label={t('phadm.tiles.month')} value={inr(ps.reduce((a, p) => a + p.monthPaise, 0))} />
        <Tile icon={Wallet} tone="sky" label={t('phadm.tiles.charged')} value={inr(ps.reduce((a, p) => a + p.monthChargedPaise, 0))} />
        <Tile icon={Undo2} tone="rose" label={t('phadm.tiles.refunds')} value={inr(ps.reduce((a, p) => a + p.monthRefundPaise, 0))} />
      </div>
      <div className="flex flex-wrap items-center gap-3"><h3 className="font-semibold">{t('hshell.pharmacies')}</h3><span className="text-xs text-slate-500">{t('phadm.oneLogin')}</span><span className="flex-1" />
        <Button kind="primary" icon={Plus} onClick={() => setDialog({ kind: 'add' })}>{t('phadm.add')}</Button></div>
      {ps.length === 0 ? <div className={CARD}><Empty icon={Store} title={t('phadm.emptyTitle')} text={t('phadm.empty')} action={<Button kind="primary" icon={Plus} onClick={() => setDialog({ kind: 'add' })}>{t('phadm.add')}</Button>} /></div>
        : <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">{ps.map((p, i) => {
          const off = p.status !== 'active'
          return <article key={p.id} className={`${CARD} overflow-hidden ${off ? 'opacity-70' : ''}`}><div className="h-1.5" style={{ background: PAL[i % PAL.length] }} /><div className="p-5">
            <div className="flex items-start gap-3"><span className={`grid h-11 w-11 place-items-center rounded-xl ${TONES.emerald}`}><Store className="h-5 w-5" /></span>
              <div className="min-w-0 flex-1"><p className="truncate font-semibold">{p.name}</p><p className="truncate text-xs text-slate-500">{p.location}</p></div>{off ? <Badge tone="slate">{t('pharm.paused')}</Badge> : <Badge tone="emerald">{t('phadm.activeOne')}</Badge>}</div>
            <div className="mt-4 grid grid-cols-3 gap-2 text-center">{[[t('phadm.today'), inr(p.todayPaise)], [t('phadm.bills'), String(p.todaySales)], [t('phadm.monthShort'), inr(p.monthPaise + p.monthChargedPaise)]].map(([l, v]) => (
              <div key={l} className="rounded-xl bg-slate-50 px-2 py-2 dark:bg-slate-800/60"><p className="text-sm font-bold tabular-nums">{v}</p><p className="text-[11px] text-slate-500">{l}</p></div>))}</div>
            <div className="mt-3 flex items-center gap-2 rounded-xl border border-slate-200 px-3 py-2 text-xs dark:border-slate-700"><KeyRound className="h-3.5 w-3.5 text-slate-400" /><span className="flex-1 truncate">{p.counter ? <b>{p.counter}</b> : <span className="text-amber-600">{t('phadm.noLogin')}</span>}</span></div>
            {off && p.pauseReason && <p className="mt-2 text-xs text-slate-500">{t('phadm.why', { reason: p.pauseReason })}</p>}
            <div className="mt-4 flex flex-wrap gap-2">
              <Button kind="soft" icon={ShoppingCart} size="h-8 px-3" onClick={() => open(p)}>{t('hshell.pos')}</Button>
              <Button icon={PenLine} size="h-8 px-3" onClick={() => setDialog({ kind: 'edit', p })}>{t('phadm.edit')}</Button>
              {off ? <Button icon={Play} size="h-8 px-3" onClick={() => void resume(p)}>{t('phadm.resume')}</Button> : <Button icon={Pause} size="h-8 px-3" onClick={() => setDialog({ kind: 'pause', p })}>{t('phadm.pause')}</Button>}
            </div></div></article>
        })}</div>}
      {ps.length > 0 && <div className={CARD}><CardHead title={t('phadm.compare')} sub={t('phadm.thisMonth')} />
        <Table minWidth="760px" rows={ps} rowKey={(p) => p.id} columns={[
          { head: t('phadm.pharmacy'), cell: (p) => <span className="inline-flex items-center gap-2 font-medium"><span className="h-2.5 w-2.5 rounded-full" style={{ background: PAL[ps.indexOf(p) % PAL.length] }} />{p.name}</span> },
          { head: t('phadm.bills'), cell: (p) => <span className="tabular-nums">{p.monthSales}</span> },
          { head: t('phadm.counter'), right: true, cell: (p) => <span className="font-semibold tabular-nums">{inr(p.monthPaise)}</span> },
          { head: t('phadm.toBills'), right: true, cell: (p) => <span className="tabular-nums">{inr(p.monthChargedPaise)}</span> },
          { head: t('phadm.refunds'), right: true, cell: (p) => <span className="tabular-nums text-rose-600">{inr(p.monthRefundPaise)}</span> },
          { head: t('phadm.share'), cell: (p) => { const pct = ((p.monthPaise + p.monthChargedPaise) / total) * 100
            return <div className="flex items-center gap-2"><div className="h-2 w-24 overflow-hidden rounded-full bg-slate-100 dark:bg-slate-800"><div className="h-full rounded-full" style={{ width: `${pct}%`, background: PAL[ps.indexOf(p) % PAL.length] }} /></div><span className="text-xs tabular-nums">{Math.round(pct)}%</span></div> } },
        ]} /></div>}
      <Note tone="sky" icon={Info}>{t('phadm.note')}</Note>
      {dialog?.kind === 'add' && <PharmacyDialog onClose={() => setDialog(null)} />}
      {dialog?.kind === 'edit' && <PharmacyDialog p={dialog.p} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'pause' && <PauseDialog p={dialog.p} onClose={() => setDialog(null)} />}
    </div>
  )
}

function PharmacyDialog({ p, onClose }: { p?: Pharmacy; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = usePharmacies()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [name, setName] = useState(p?.name ?? '')
  const [place, setPlace] = useState(p?.locationId ?? '')
  const [login, setLogin] = useState(p?.counterUserId ?? '')
  const places = (q.data?.places ?? []).filter((x) => !x.used || x.id === p?.locationId)
  const send = () => {
    if (!name.trim()) return submit.fail({ name: t('phadm.err.name') })
    if (!p && !place) return submit.fail({ locationId: t('phadm.err.place') })
    void submit.run(async () => {
      if (p) await hospital.put(`/pharmacies/${p.id}`, { name: name.trim(), counterUserId: login, version: p.version })
      else await hospital.post('/pharmacies', { key, name: name.trim(), locationId: place, counterUserId: login })
      toast(t(p ? 'phadm.saved' : 'phadm.added'), name.trim(), 'emerald', CircleCheck)
      refreshPharmacy(qc)
      onClose()
    })
  }
  return (
    <Modal title={t(p ? 'phadm.editTitle' : 'phadm.add')} icon={Store} tone="emerald" ok={t(p ? 'common.save' : 'phadm.add')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4">
        <Field label={t('phadm.name')} required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} error={submit.fields.name} />
        {!p && (places.length ? <Select label={t('phadm.place')} required value={place} onChange={(e) => setPlace(e.target.value)} error={submit.fields.locationId}
          options={[['', t('phadm.pickPlace')], ...places.map((x) => [x.id, x.name] as [string, string])]} hint={t('phadm.placeHint')} />
          : <Note tone="amber" icon={Info}>{t('phadm.noPlace')}</Note>)}
        <Select label={t('phadm.login')} value={login} onChange={(e) => setLogin(e.target.value)} error={submit.fields.counterUserId}
          options={[['', t('phadm.noLoginPick')], ...(q.data?.people ?? []).map((x) => [x.id, x.name] as [string, string])]} hint={t('phadm.loginHint')} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function PauseDialog({ p, onClose }: { p: Pharmacy; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [reason, setReason] = useState('')
  const send = () => {
    if (!reason.trim()) return submit.fail({ reason: t('phadm.err.reason') })
    void submit.run(async () => {
      await hospital.post(`/pharmacies/${p.id}/pause`, { reason: reason.trim() })
      toast(t('phadm.paused'), p.name, 'slate', Pause)
      refreshPharmacy(qc)
      onClose()
    })
  }
  return (
    <Modal title={t('phadm.pauseTitle', { name: p.name })} icon={Store} tone="rose" danger ok={t('phadm.pause')} submit={submit} onSubmit={send} onClose={onClose}>
      <p className="mb-4 text-sm text-slate-600 dark:text-slate-300">{t('phadm.pauseText')}</p>
      <Field label={t('phadm.reason')} required maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
