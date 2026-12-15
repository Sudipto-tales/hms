import { useQueryClient } from '@tanstack/react-query'
import { Ban, BedDouble, CircleX, LogIn, LogOut, Settings2, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { inr } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { Bar, CardHead, Note, Table } from '../../../ui/display.tsx'
import { Field, Segmented } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { useLive } from '../appointments/appointments.ts'
import { fmtDate } from '../../../lib/date.ts'
import { BST, occupancy, useBoard, type BedRow, type BedStatus, type Ward } from './beds.ts'
import { bedStream, useAdmissions, type Admission } from './ipd.ts'
import { AdmissionDialog, AdmitDialog, KindBadge } from './ipdDialogs.tsx'

/** demo pages-ops renderBeds, with admit, transfer and discharge (step 21). */
export default function BedsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.beds')]]
  if (!can(me, 'bed:manage')) return <Page title={t('hshell.beds')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.beds')} sub={t('beds.sub')} crumbs={crumbs}><Loaded /></Page>
}

type Open = { kind: 'bed'; bed: BedRow; ward: Ward } | { kind: 'admit'; bed?: string } | { kind: 'stay'; id: string }

function Loaded() {
  const { t } = useTranslation()
  const q = useBoard()
  const adm = useAdmissions()
  useLive(bedStream(), ['beds'])
  const [ward, setWard] = useState('all')
  const [open, setOpen] = useState<Open | null>(null)
  if (!q.data || !adm.data) return <div className={CARD}>{q.isError || adm.isError ? <Failed onRetry={() => { void q.refetch(); void adm.refetch() }} /> : <Loading />}</div>
  const wards = q.data.wards.filter((w) => w.beds.length > 0)
  const setUp = q.data.canSetUp && <Link to="/beds/setup" className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-teal-600 px-3.5 text-sm font-semibold text-white shadow-sm hover:bg-teal-700"><Settings2 className="h-4 w-4" />{t('beds.setUp')}</Link>
  if (wards.length === 0) return <div className={CARD}><Empty icon={BedDouble} title={t('beds.noWards')} text={t(q.data.canSetUp ? 'beds.noWardsText' : 'beds.noWardsAsk')} action={setUp || undefined} /></div>
  const inBed = new Map(adm.data.admitted.map((a) => [a.bedId, a]))
  const shownStatus = (b: BedRow): Shown => (b.status === 'occupied' && inBed.get(b.id)?.status === 'advised' ? 'advised' : b.status)
  const beds = wards.flatMap((w) => w.beds)
  const shown = ward === 'all' ? wards : wards.filter((w) => w.id === ward)
  const click = (b: BedRow, w: Ward) => {
    const a = inBed.get(b.id)
    if (a) return setOpen({ kind: 'stay', id: a.id })
    setOpen({ kind: 'bed', bed: b, ward: w })
  }
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
        {SHOWN.map((s) => {
          const st = SHOWN_STYLE[s], Icon = st.icon
          return (
            <div key={s} className={`${CARD} p-4`}>
              <div className="flex items-center gap-2"><span className={`grid h-8 w-8 place-items-center rounded-lg ${TONES[st.tone]}`}><Icon className="h-4 w-4" /></span><p className="text-xl font-bold tabular-nums">{beds.filter((b) => shownStatus(b) === s).length}</p></div>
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
          <Button kind="primary" icon={LogIn} onClick={() => setOpen({ kind: 'admit' })}>{t('adm.title')}</Button>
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
                    const ss = shownStatus(b), st = SHOWN_STYLE[ss], Icon = st.icon, a = inBed.get(b.id)
                    return (
                      <button key={b.id} type="button" onClick={() => click(b, w)} title={a ? `${a.patient.name} · ${t(`beds.status.${ss}`)}` : t(`beds.status.${ss}`)}
                        className={`rounded-xl border p-2 text-left text-xs transition hover:-translate-y-0.5 hover:shadow-md ${st.border} ${TONES[st.tone]} dark:border-slate-700`}>
                        <span className="flex items-center justify-between font-bold">{b.code}<Icon className="h-3.5 w-3.5" /></span>
                        <span className="mt-1 block truncate">{a ? a.patient.name.split(' ')[0] : b.status === 'blocked' && b.blockReason ? b.blockReason : t(`beds.status.${ss}`)}</span>
                      </button>
                    )
                  })}
                </div>
              </section>
            )
          })}
        </div>
      </div>
      {adm.data.discharged.length > 0 && <Discharged rows={adm.data.discharged} onOpen={(id) => setOpen({ kind: 'stay', id })} />}
      {open?.kind === 'bed' && <BedDialog bed={open.bed} ward={open.ward} onClose={() => setOpen(null)} onAdmit={() => setOpen({ kind: 'admit', bed: open.bed.id })} />}
      {open?.kind === 'admit' && <AdmitDialog wards={wards} doctors={adm.data.doctors} bedId={open.bed} onClose={() => setOpen(null)} />}
      {open?.kind === 'stay' && <AdmissionDialog id={open.id} wards={wards} onClose={() => setOpen(null)} />}
    </div>
  )
}

/** Built from the kit: the last 7 days' discharges, to reopen the summary or bed-days. */
function Discharged({ rows, onOpen }: { rows: Admission[]; onOpen: (id: string) => void }) {
  const { t } = useTranslation()
  return (
    <div className={CARD}><CardHead title={t('adm.recent')} sub={t('adm.recentSub')} />
      <Table rows={rows} rowKey={(a) => a.id} minWidth="640px" columns={[
        { head: t('adm.patient'), cell: (a) => <button type="button" className="text-left font-medium hover:underline" onClick={() => onOpen(a.id)}>{a.patient.name}<span className="block font-mono text-xs text-slate-500">{a.patient.mrn} · {a.number}</span></button> },
        { head: t('adm.lastBed'), cell: (a) => `${a.bed} · ${a.ward}` },
        { head: t('adm.left'), cell: (a) => (a.dischargedAt ? fmtDate(a.dischargedAt.slice(0, 10)) : '') },
        { head: t('adm.los'), cell: (a) => t('adm.days', { count: a.days }) },
        { head: t('adm.kind'), cell: (a) => a.dischargeKind && <KindBadge k={a.dischargeKind} /> },
      ]} />
    </div>
  )
}

type Shown = BedStatus | 'advised'
const SHOWN: Shown[] = ['available', 'occupied', 'advised', 'cleaning', 'blocked']
const SHOWN_STYLE: Record<Shown, (typeof BST)[BedStatus]> = { ...BST, advised: { tone: 'amber', icon: LogOut, border: 'border-amber-200' } }

/** demo on('bed'): a cleaning bed is marked ready; a free bed is admitted to (demo admitTo), or goes to cleaning or is blocked. */
function BedDialog({ bed, ward, onClose, onAdmit }: { bed: BedRow; ward: Ward; onClose: () => void; onAdmit: () => void }) {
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
      {bed.status === 'available' && <Button kind="primary" icon={LogIn} disabled={submit.busy} onClick={onAdmit}>{t('adm.here')}</Button>}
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
