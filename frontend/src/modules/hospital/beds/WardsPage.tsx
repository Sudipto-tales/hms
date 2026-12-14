import { useQueryClient } from '@tanstack/react-query'
import { BedDouble, CircleX, DoorClosed, DoorOpen, Pencil, Plus, RotateCcw, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { inr } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Badge, CardHead, Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { batchCodes, checkBatch, useWards, type Board, type Kind, type Ward } from './beds.ts'

/** No demo screen (the demo says "Add wards and beds in Settings"): built from the kit. */
export default function WardsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.beds'), '/beds'], [t('hshell.wards')]]
  if (!can(me, 'ward:manage')) return <Page title={t('hshell.wards')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.wards')} sub={t('wards.sub')} crumbs={crumbs}><Loaded /></Page>
}

type Dialog = { kind: 'ward'; ward?: Ward } | { kind: 'beds'; ward: Ward } | { kind: 'close'; ward: Ward } | null

function Loaded() {
  const { t } = useTranslation()
  const q = useWards()
  const queries = useQueryClient()
  const [dialog, setDialog] = useState<Dialog>(null)
  const [busy, setBusy] = useState('')
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const data = q.data
  const put = async (path: string, body: unknown, done: string) => {
    if (busy) return
    setBusy(path)
    try {
      await hospital.put(path, body)
      toast(done, '', 'teal', BedDouble)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      setBusy('')
      void queries.invalidateQueries({ queryKey: ['beds'] })
    }
  }
  const add = <Button kind="primary" icon={Plus} onClick={() => setDialog({ kind: 'ward' })}>{t('wards.add')}</Button>
  return (
    <div className="fade-in space-y-5">
      {data.prices?.length === 0 && <Note tone="amber" icon={BedDouble}>{t('wards.noPrices')}</Note>}
      <div className={CARD}>
        <CardHead title={t('wards.title', { branch: data.branch.name })} sub={t('wards.count', { count: data.wards.length })} right={data.wards.length > 0 && add} />
        {data.wards.length === 0 ? <Empty icon={BedDouble} tone="teal" title={t('wards.none')} text={t('wards.noneText')} action={add} /> : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {data.wards.map((w) => (
              <li key={w.id} className={`px-5 py-4 ${w.active ? '' : 'opacity-60'}`}>
                <div className="flex flex-wrap items-center gap-2">
                  <p className="font-semibold text-slate-900 dark:text-white">{w.name}</p>
                  <Badge tone="sky">{t(`wards.kinds.${w.kind}`)}</Badge>
                  {w.floor && <span className="text-xs text-slate-500">{t('wards.floorOf', { floor: w.floor })}</span>}
                  {!w.active && <Badge tone="slate" icon={DoorClosed}>{t('wards.closed')}</Badge>}
                  <span className="text-xs text-slate-500">{w.pricePaise != null ? t('beds.perDay', { price: inr(w.pricePaise) }) : t('wards.noPrice')}</span>
                  <span className="flex-1" />
                  <Button icon={Pencil} size="h-8 px-3" onClick={() => setDialog({ kind: 'ward', ward: w })}>{t('wards.edit')}</Button>
                  {w.active && <Button icon={Plus} size="h-8 px-3" onClick={() => setDialog({ kind: 'beds', ward: w })}>{t('wards.addBeds')}</Button>}
                  {w.active
                    ? <Button icon={DoorClosed} size="h-8 px-3" onClick={() => setDialog({ kind: 'close', ward: w })}>{t('wards.close')}</Button>
                    : <Button icon={DoorOpen} size="h-8 px-3" disabled={!!busy} onClick={() => void put(`/wards/${w.id}/active`, { active: true }, t('wards.opened'))}>{t('wards.open')}</Button>}
                </div>
                {w.beds.length === 0 ? <p className="mt-2 text-xs text-slate-500">{t('wards.noBeds')}</p> : (
                  <div className="mt-3 flex flex-wrap gap-1.5">
                    {w.beds.map((b) => (
                      <span key={b.id} className={`inline-flex items-center gap-1 rounded-lg border px-2 py-1 text-xs font-medium ${b.active ? 'border-slate-200 text-slate-700 dark:border-slate-700 dark:text-slate-200' : 'border-dashed border-slate-200 text-slate-400 line-through dark:border-slate-700'}`}>
                        {b.code}
                        {w.active && b.status !== 'occupied' && (
                          <button type="button" className="rounded p-0.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800" disabled={!!busy}
                            aria-label={t(b.active ? 'wards.removeBed' : 'wards.restoreBed', { bed: b.code })}
                            onClick={() => void put(`/beds/${b.id}/active`, { active: !b.active }, t(b.active ? 'wards.bedRemoved' : 'wards.bedRestored', { bed: b.code }))}>
                            {b.active ? <X className="h-3 w-3" /> : <RotateCcw className="h-3 w-3" />}
                          </button>
                        )}
                      </span>
                    ))}
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
      {dialog?.kind === 'ward' && <WardDialog data={data} ward={dialog.ward} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'beds' && <BedsDialog ward={dialog.ward} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'close' && <CloseDialog ward={dialog.ward} onClose={() => setDialog(null)} />}
    </div>
  )
}

function WardDialog({ data, ward, onClose }: { data: Board; ward?: Ward; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [f, setF] = useState({ name: ward?.name ?? '', kind: (ward?.kind ?? 'general') as Kind, floor: ward?.floor ?? '', tariffId: ward?.tariffId ?? '' })
  const send = () => {
    if (!f.name.trim()) return submit.fail({ name: t('common.required') })
    void submit.run(async () => {
      if (ward) await hospital.put(`/wards/${ward.id}`, f)
      else await hospital.post('/wards', { ...f, branchId: data.branch.id })
      void queries.invalidateQueries({ queryKey: ['beds'] })
      toast(t(ward ? 'wards.saved' : 'wards.added'), f.name, 'teal', BedDouble)
      onClose()
    }, (e) => {
      if (e.code === 'ward_exists') { submit.fail({ name: e.message }); return true }
    })
  }
  const prices = data.prices ?? []
  return (
    <Modal title={t(ward ? 'wards.edit' : 'wards.add')} sub={data.branch.name} icon={BedDouble} ok={t(ward ? 'wards.save' : 'wards.add')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('wards.name')} required maxLength={60} placeholder={t('wards.namePh')} value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} error={submit.fields.name} />
        <Select label={t('wards.kind')} value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value as Kind })} options={data.kinds.map((k): [string, string] => [k, t(`wards.kinds.${k}`)])} error={submit.fields.kind} />
        <Field label={t('wards.floor')} maxLength={30} placeholder={t('wards.floorPh')} value={f.floor} onChange={(e) => setF({ ...f, floor: e.target.value })} error={submit.fields.floor} />
        <Select label={t('wards.price')} value={f.tariffId} onChange={(e) => setF({ ...f, tariffId: e.target.value })} error={submit.fields.tariffId} hint={t('wards.priceHint')}
          options={[['', t('wards.noPriceYet')], ...prices.map((p): [string, string] => [p.id, `${p.code} · ${p.name} · ${inr(p.pricePaise)}`])]} />
      </div>
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function BedsDialog({ ward, onClose }: { ward: Ward; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const next = ward.beds.length + 1
  const [f, setF] = useState({ prefix: '', from: String(next), count: '10' })
  const errors = checkBatch(f.prefix, f.from, f.count)
  const codes = Object.keys(errors).length ? [] : batchCodes(f.prefix, Number(f.from), Number(f.count))
  const send = () => {
    if (Object.keys(errors).length) return submit.fail(Object.fromEntries(Object.entries(errors).map(([k, v]) => [k, t(v)])))
    void submit.run(async () => {
      await hospital.post(`/wards/${ward.id}/beds`, { prefix: f.prefix.trim().toUpperCase(), from: Number(f.from), count: Number(f.count) })
      void queries.invalidateQueries({ queryKey: ['beds'] })
      toast(t('wards.bedsAdded', { count: codes.length }), `${codes[0]} – ${codes[codes.length - 1]} · ${ward.name}`, 'teal', BedDouble)
      onClose()
    }, (e) => {
      if (e.code === 'bed_exists') { submit.fail({ from: e.message }); return true }
    })
  }
  return (
    <Modal title={t('wards.addBeds')} sub={ward.name} icon={Plus} ok={t('wards.addBeds')} submit={submit} onSubmit={send} onClose={onClose}>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label={t('wards.prefix')} mono maxLength={6} placeholder="B-" hint={t('wards.prefixHint')} value={f.prefix} onChange={(e) => setF({ ...f, prefix: e.target.value })} error={submit.fields.prefix} />
        <Field label={t('wards.from')} type="number" min={1} max={9999} value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} error={submit.fields.from} />
        <Field label={t('wards.howMany')} type="number" min={1} max={100} value={f.count} onChange={(e) => setF({ ...f, count: e.target.value })} error={submit.fields.count} />
      </div>
      {codes.length > 0 && <p className="mt-3 text-sm text-slate-600 dark:text-slate-300">{t('wards.willAdd', { count: codes.length, first: codes[0], last: codes[codes.length - 1] })}</p>}
      {submit.error && <div className="mt-4"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function CloseDialog({ ward, onClose }: { ward: Ward; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  return (
    <Modal title={t('wards.closeTitle', { ward: ward.name })} icon={DoorClosed} tone="rose" danger ok={t('wards.close')} submit={submit} onClose={onClose}
      onSubmit={() => void submit.run(async () => {
        await hospital.put(`/wards/${ward.id}/active`, { active: false })
        void queries.invalidateQueries({ queryKey: ['beds'] })
        toast(t('wards.closedDone'), ward.name, 'slate', DoorClosed)
        onClose()
      })}>
      <p className="text-sm text-slate-600 dark:text-slate-300">{t('wards.closeText')}</p>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
