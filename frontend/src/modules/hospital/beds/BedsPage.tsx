import { useQueryClient } from '@tanstack/react-query'
import { Ban, BedDouble, CircleX, Settings2, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { inr } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Bar, Note } from '../../../ui/display.tsx'
import { Field, Segmented } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { BST, STATUSES, occupancy, useBoard, type BedRow, type BedStatus, type Ward } from './beds.ts'

/** demo pages-ops renderBeds. Admit, transfer and discharge come with step 21. */
export default function BedsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.beds')]]
  if (!can(me, 'bed:manage')) return <Page title={t('hshell.beds')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.beds')} sub={t('beds.sub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const q = useBoard()
  const [ward, setWard] = useState('all')
  const [open, setOpen] = useState<{ bed: BedRow; ward: Ward } | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const wards = q.data.wards.filter((w) => w.beds.length > 0)
  const setUp = q.data.canSetUp && <Link to="/beds/setup" className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-teal-600 px-3.5 text-sm font-semibold text-white shadow-sm hover:bg-teal-700"><Settings2 className="h-4 w-4" />{t('beds.setUp')}</Link>
  if (wards.length === 0) return <div className={CARD}><Empty icon={BedDouble} title={t('beds.noWards')} text={t(q.data.canSetUp ? 'beds.noWardsText' : 'beds.noWardsAsk')} action={setUp || undefined} /></div>
  const beds = wards.flatMap((w) => w.beds)
  const shown = ward === 'all' ? wards : wards.filter((w) => w.id === ward)
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        {STATUSES.map((s) => {
          const Icon = BST[s].icon
          return (
            <div key={s} className={`${CARD} p-4`}>
              <div className="flex items-center gap-2"><span className={`grid h-8 w-8 place-items-center rounded-lg ${TONES[BST[s].tone]}`}><Icon className="h-4 w-4" /></span><p className="text-xl font-bold tabular-nums">{beds.filter((b) => b.status === s).length}</p></div>
              <p className="mt-1 text-xs text-slate-500">{t(`beds.status.${s}`)}</p>
            </div>
          )
        })}
      </div>
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <Segmented label={t('beds.ward')} value={ward} onChange={setWard} options={[['all', t('beds.allWards')], ...wards.map((w): [string, string] => [w.id, w.name])]} />
          <span className="flex-1" />
          {q.data.canSetUp && <Link to="/beds/setup" className="inline-flex h-9 items-center gap-1.5 rounded-xl px-3.5 text-sm font-semibold text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800"><Settings2 className="h-4 w-4" />{t('beds.setUp')}</Link>}
        </div>
        <div className="space-y-6 p-5">
          {shown.map((w) => {
            const o = occupancy(w)
            return (
              <section key={w.id}>
                <div className="mb-3 flex items-center gap-3">
                  <h3 className="font-semibold">{w.name}</h3>
                  <span className="text-xs text-slate-500">{t('beds.occupied', { occ: o.occ, total: o.total })}{w.pricePaise != null ? ` · ${t('beds.perDay', { price: inr(w.pricePaise) })}` : ''}</span>
                  <div className="max-w-[160px] flex-1"><Bar pct={o.pct} tone={o.pct > 85 ? 'rose' : 'teal'} label={t('beds.occupancyOf', { ward: w.name })} /></div>
                </div>
                <div className="grid grid-cols-3 gap-2 sm:grid-cols-6 lg:grid-cols-8 xl:grid-cols-10">
                  {w.beds.map((b) => {
                    const st = BST[b.status], Icon = st.icon
                    return (
                      <button key={b.id} type="button" onClick={() => setOpen({ bed: b, ward: w })} title={t(`beds.status.${b.status}`)}
                        className={`rounded-xl border p-2 text-left text-xs transition hover:-translate-y-0.5 hover:shadow-md ${st.border} ${TONES[st.tone]} dark:border-slate-700`}>
                        <span className="flex items-center justify-between font-bold">{b.code}<Icon className="h-3.5 w-3.5" /></span>
                        <span className="mt-1 block truncate">{b.status === 'blocked' && b.blockReason ? b.blockReason : t(`beds.status.${b.status}`)}</span>
                      </button>
                    )
                  })}
                </div>
              </section>
            )
          })}
        </div>
      </div>
      {open && <BedDialog bed={open.bed} ward={open.ward} onClose={() => setOpen(null)} />}
    </div>
  )
}

/** demo on('bed'): a cleaning bed is marked ready; here a free bed can also go to cleaning or be blocked. */
function BedDialog({ bed, ward, onClose }: { bed: BedRow; ward: Ward; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const [blocking, setBlocking] = useState(false)
  const [reason, setReason] = useState('')
  const set = (status: BedStatus, why = '') => {
    if (status === 'blocked' && !why.trim()) return submit.fail({ reason: t('common.required') })
    void submit.run(async () => {
      await hospital.put(`/beds/${bed.id}/status`, { status, reason: why })
      void queries.invalidateQueries({ queryKey: ['beds'] })
      toast(t(`beds.done.${status}`), `${bed.code} · ${ward.name}`, BST[status].tone, BST[status].icon)
      onClose()
    })
  }
  const title = `${bed.code} · ${ward.name}`
  if (bed.status === 'occupied') {
    return <Modal title={title} icon={BedDouble} tone="sky" onClose={onClose} foot={false}><Note tone="sky" icon={BedDouble}>{t('beds.occupiedNote')}</Note></Modal>
  }
  if (blocking) {
    return (
      <Modal title={t('beds.blockTitle', { bed: bed.code })} icon={Ban} tone="rose" danger ok={t('beds.block')} submit={submit} onSubmit={() => set('blocked', reason)} onClose={onClose}>
        <Field label={t('beds.reason')} placeholder={t('beds.reasonPh')} required maxLength={120} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} />
        {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
      </Modal>
    )
  }
  const foot = (
    <>
      {bed.status !== 'blocked' && <Button icon={Ban} disabled={submit.busy} onClick={() => setBlocking(true)}>{t('beds.block')}</Button>}
      {bed.status === 'available' && <Button icon={Sparkles} disabled={submit.busy} onClick={() => set('cleaning')}>{t('beds.toCleaning')}</Button>}
      {bed.status !== 'available' && <Button kind="primary" icon={BST.available.icon} disabled={submit.busy} onClick={() => set('available')}>{t(bed.status === 'cleaning' ? 'beds.markReady' : 'beds.unblock')}</Button>}
    </>
  )
  return (
    <Modal title={title} sub={t(`beds.status.${bed.status}`)} icon={BST[bed.status].icon} tone={BST[bed.status].tone} onClose={onClose} foot={foot}>
      <p className="text-sm text-slate-600 dark:text-slate-300">{t(`beds.about.${bed.status}`, { reason: bed.blockReason })}</p>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
