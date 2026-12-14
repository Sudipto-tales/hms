import { useQueryClient } from '@tanstack/react-query'
import { CircleX, Pencil, Plus, ShieldCheck, Store, Warehouse } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { inr, rupeesOf, toPaise } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note } from '../../../ui/display.tsx'
import { Field, Select, Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { PLACE_KINDS, refreshStock, useLimits, usePlaces, useValues, type Branch, type Place, type PlaceKind } from './stock.ts'

/** Stock places per branch, their value, and the approval limits. No demo screen: built from the kit. */
export default function PlacesPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.stock'), '/stock'], [t('hshell.places')]]
  if (!can(me, 'stock:view')) return <Page title={t('hshell.places')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.places')} sub={t('places.sub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const me = useMe()
  const q = usePlaces()
  const values = useValues()
  const [editing, setEditing] = useState<Place | 'new' | null>(null)
  if (!q.data || !values.data) return <div className={CARD}>{q.isError || values.isError ? <Failed onRetry={() => { void q.refetch(); void values.refetch() }} /> : <Loading />}</div>
  const manage = can(me, 'item:manage')
  const valueOf = (id: string) => values.data.values.find((v) => v.place.id === id)
  const total = values.data.values.reduce((a, v) => a + v.costPaise, 0)
  return (
    <div className="fade-in space-y-5">
      <div className={CARD}>
        <CardHead title={t('places.title')} sub={t('places.total', { value: inr(total) })} right={manage && <Button kind="primary" icon={Plus} onClick={() => setEditing('new')}>{t('places.add')}</Button>} />
        {q.data.places.length === 0
          ? <Empty icon={Warehouse} tone="teal" title={t('stock.noPlaces')} text={t(manage ? 'stock.noPlacesText' : 'stock.noPlacesView')} />
          : <ul className="divide-y divide-slate-100 dark:divide-slate-800">
              {q.data.places.map((p) => {
                const v = valueOf(p.id)
                return (
                  <li key={p.id} className={`flex flex-wrap items-center gap-3 px-5 py-3 ${p.active ? '' : 'opacity-60'}`}>
                    <span className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-teal-50 text-teal-600 dark:bg-teal-500/10 dark:text-teal-300"><Store className="h-4 w-4" /></span>
                    <div className="min-w-0 flex-1"><p className="text-sm font-medium">{p.name}</p><p className="text-xs text-slate-500">{t(`places.kind.${p.kind}`)} · {p.branch}</p></div>
                    {v && <span className="text-right text-xs text-slate-500"><b className="block text-sm tabular-nums text-slate-900 dark:text-white">{inr(v.costPaise)}</b>{t('places.items', { n: v.items })}{v.expiredPaise > 0 && <span className="text-rose-600"> · {t('places.expired', { value: inr(v.expiredPaise) })}</span>}</span>}
                    <Badge tone={p.active ? 'emerald' : 'slate'}>{t(p.active ? 'sup.active' : 'places.closed')}</Badge>
                    {p.can.includes('item:manage') && <IconButton icon={Pencil} label={t('places.edit', { name: p.name })} onClick={() => setEditing(p)} />}
                  </li>
                )
              })}
            </ul>}
      </div>
      <LimitsCard />
      {editing && <PlaceDialog place={editing === 'new' ? null : editing} branches={q.data.branches} onClose={() => setEditing(null)} />}
    </div>
  )
}

function PlaceDialog({ place: p, branches, onClose }: { place: Place | null; branches: Branch[]; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const submit = useSubmit()
  const [key] = useState(() => crypto.randomUUID())
  const [name, setName] = useState(p?.name ?? '')
  const [kind, setKind] = useState<PlaceKind>(p?.kind ?? 'store')
  const [branch, setBranch] = useState(p?.branchId ?? branches[0]?.id ?? '')
  const [active, setActive] = useState(p?.active ?? true)
  const send = () => {
    if (!name.trim()) return submit.fail({ name: t('common.required') })
    void submit.run(async () => {
      if (p) await hospital.put(`/stock/places/${p.id}`, { name: name.trim(), active })
      else await hospital.post('/stock/places', { key, branchId: branch, name: name.trim(), kind })
      refreshStock(qc)
      toast(t('places.saved'), name.trim(), 'teal', Store)
      onClose()
    })
  }
  const e = submit.fields
  return (
    <Modal title={t(p ? 'places.editTitle' : 'places.addTitle')} icon={Warehouse} tone="teal" ok={t('common.save')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('places.name')} required full maxLength={60} placeholder={t('places.namePh')} value={name} onChange={(ev) => setName(ev.target.value)} error={e.name} />
        <Select label={t('places.kindLabel')} value={kind} disabled={!!p} onChange={(ev) => setKind(ev.target.value as PlaceKind)} error={e.kind} options={PLACE_KINDS.map((k): [string, string] => [k, t(`places.kind.${k}`)])} />
        <Select label={t('places.branch')} value={branch} disabled={!!p} onChange={(ev) => setBranch(ev.target.value)} error={e.branchId} options={branches.map((b): [string, string] => [b.id, b.name])} />
        {p && <label className="flex items-center gap-3 sm:col-span-2"><Switch on={active} onChange={setActive} label={t('places.open')} /><span className="text-sm">{t('places.open')}</span></label>}
      </div>
      {!p && <div className="mt-4"><Note tone="sky" icon={Store}>{t('places.help')}</Note></div>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

/** Doc i20a rule 8: above these, someone other than the person who entered it approves. */
function LimitsCard() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useLimits()
  const submit = useSubmit()
  const [f, setF] = useState<{ po: string; adjust: string } | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const v = f ?? { po: rupeesOf(q.data.limits.poLimitPaise), adjust: rupeesOf(q.data.limits.adjustLimitPaise) }
  const send = () => {
    const po = toPaise(v.po), adjust = toPaise(v.adjust), bad: Record<string, string> = {}
    if (Number.isNaN(po)) bad.poLimitPaise = t('sup.err.amount')
    if (Number.isNaN(adjust)) bad.adjustLimitPaise = t('sup.err.amount')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await hospital.put('/stock/limits', { poLimitPaise: po, adjustLimitPaise: adjust })
      refreshStock(qc)
      setF(null)
      toast(t('places.limitsSaved'), '', 'teal', ShieldCheck)
    })
  }
  return (
    <form ref={submit.form} className={CARD} onSubmit={(ev) => { ev.preventDefault(); send() }} noValidate>
      <CardHead title={t('places.limits')} sub={t('places.limitsSub')} />
      <div className="grid gap-4 p-5 sm:grid-cols-2">
        <Field label={t('places.poLimit')} inputMode="decimal" disabled={!q.data.canEdit} value={v.po} onChange={(ev) => setF({ ...v, po: ev.target.value })} error={submit.fields.poLimitPaise} hint={t('places.zeroAll')} />
        <Field label={t('places.adjustLimit')} inputMode="decimal" disabled={!q.data.canEdit} value={v.adjust} onChange={(ev) => setF({ ...v, adjust: ev.target.value })} error={submit.fields.adjustLimitPaise} hint={t('places.zeroAll')} />
      </div>
      {q.data.canEdit && <div className="flex justify-end border-t border-slate-100 px-5 py-3 dark:border-slate-800"><Button kind="primary" type="submit" disabled={submit.busy || !f}>{t('common.save')}</Button></div>}
      {submit.error && <div className="px-5 pb-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </form>
  )
}
