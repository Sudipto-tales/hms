import { useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Check, CircleX, Eye, PenLine, Plus, ScanLine, Siren, XCircle, Zap } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, CardHead } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, initials } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { CancelDialog, OrderDialog, SheetDialog, StudyDialog } from './dialogs.tsx'
import { MODALITIES, TILES, TONE, refreshRad, sortStudies, useCriticals, useWorklist, type Modality, type Status, type Study } from './rad.ts'

/** demo pages-care renderRad. */
export default function RadiologyPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.radiology')]]
  if (!can(me, 'rad:read')) return <Page title={t('hshell.radiology')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.radiology')} sub={t('rad.sub')} crumbs={crumbs}><Loaded /></Page>
}

export function RadBadge({ status }: { status: Status }) {
  const { t } = useTranslation()
  return <Badge tone={TONE[status]}>{t(`rad.status.${status}`)}</Badge>
}

type Dialog = { kind: 'order' } | { kind: 'cancel'; study: Study } | { kind: 'study'; id: string } | { kind: 'sheet'; id: string }

function Loaded() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useWorklist()
  const [mod, setMod] = useState<Modality | 'all'>('all')
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const running = useRef(false)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const { orders, canWork, canReport, canOrder } = q.data
  const list = sortStudies(orders.filter((x) => mod === 'all' || x.modality === mod))

  const move = async (x: Study, to: 'start' | 'done') => {
    if (running.current) return
    running.current = true
    try {
      await hospital.post(`/radiology/orders/${x.id}/${to}`, {})
      toast(t(to === 'start' ? 'rad.started' : 'rad.scanDone'), `${t(`rad.mod.${x.modality}`)} ${x.study} · ${x.patient.name}`, 'violet', ScanLine)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      running.current = false
      refreshRad(qc)
    }
  }
  const action = (x: Study) => {
    if (x.status === 'scheduled' && canWork) return <Button kind="soft" size="h-8 px-3" onClick={() => void move(x, 'start')}>{t('rad.next.scheduled')}</Button>
    if (x.status === 'scanning' && canWork) return <Button kind="soft" size="h-8 px-3" onClick={() => void move(x, 'done')}>{t('rad.next.scanning')}</Button>
    if (x.status === 'awaiting_report' && canReport) return <Button kind="primary" icon={PenLine} size="h-8 px-3" onClick={() => setDialog({ kind: 'study', id: x.id })}>{t('rad.next.awaiting_report')}</Button>
    if (x.status === 'reported') return <Button icon={Eye} size="h-8 px-3" onClick={() => setDialog({ kind: 'sheet', id: x.id })}>{t('rad.view')}</Button>
    return null
  }

  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        {TILES.map((m) => {
          const rs = orders.filter((x) => x.modality === m)
          const busy = rs.some((x) => x.status === 'scanning')
          return (
            <div key={m} className={`${CARD} p-4`}>
              <div className="flex items-center justify-between"><p className="font-semibold">{t(`rad.mod.${m}`)}</p><Badge tone={busy ? 'violet' : 'emerald'}>{t(busy ? 'rad.inUse' : 'rad.free')}</Badge></div>
              <p className="mt-2 text-2xl font-bold tabular-nums">{rs.length}</p>
              <p className="text-xs text-slate-500">{t('rad.pending', { n: rs.filter((x) => x.status !== 'reported' && x.status !== 'cancelled').length })}</p>
            </div>
          )
        })}
      </div>
      <Criticals onOpen={(id) => setDialog({ kind: 'study', id })} />
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <div className="thin-scroll max-w-full overflow-x-auto"><Segmented label={t('rad.modality')} value={mod} onChange={setMod}
            options={[['all', t('rad.all')], ...MODALITIES.map((m): [Modality, string] => [m, t(`rad.mod.${m}`)])]} /></div>
          <span className="flex-1" />
          {canOrder && <Button kind="primary" icon={Plus} onClick={() => setDialog({ kind: 'order' })}>{t('rad.newOrder')}</Button>}
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[760px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                {[t('lab.col.order'), t('lab.col.patient'), t('rad.col.study'), t('rad.col.slot'), t('lab.col.status')].map((h, i) => <th key={h} className={`${i ? 'px-3' : 'px-5'} py-3 font-semibold`}>{h}</th>)}
                <th className="px-5 py-3"><span className="sr-only">{t('lab.col.actions')}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {list.map((x) => (
                <tr key={x.id} className={`hover:bg-slate-50 dark:hover:bg-slate-800/40 ${x.status === 'cancelled' ? 'opacity-60' : ''}`}>
                  <td className="px-5 py-3"><span className="font-mono text-xs font-semibold">{x.number}</span><span className="block text-xs text-slate-500">{x.orderedBy || t('lab.selfRequest')}</span></td>
                  <td className="px-3 py-3"><div className="flex items-center gap-3"><span className={`grid h-9 w-9 shrink-0 place-items-center rounded-full text-xs font-bold ${TONES.violet}`}>{initials(x.patient.name)}</span>
                    <div className="min-w-0"><p className="truncate font-medium text-slate-900 dark:text-white">{x.patient.name}</p><p className="truncate text-xs text-slate-500 dark:text-slate-400">{x.patient.mrn}</p></div></div></td>
                  <td className="px-3 py-3"><span className="font-medium">{t(`rad.mod.${x.modality}`)}</span> · {x.study}{x.contrast && <span className="block text-xs text-amber-600">{t('rad.withContrast')}</span>}
                    {x.status === 'cancelled' && <span className="block text-xs text-rose-600 dark:text-rose-400">{x.cancelReason}</span>}</td>
                  <td className="px-3 py-3">{fmtDateTime(x.slotAt)}{x.room && <> · {x.room}</>}</td>
                  <td className="px-3 py-3"><div className="flex flex-wrap gap-1"><RadBadge status={x.status} />{x.priority === 'urgent' && <Badge tone="rose" icon={Zap}>{t('lab.urgent')}</Badge>}{x.critical && <Badge tone="rose" icon={Siren}>{t('lab.critical')}</Badge>}</div></td>
                  <td className="px-3 py-3 pr-5"><div className="flex justify-end gap-1">
                    {action(x)}
                    {(x.status === 'scanning' || x.status === 'reported') && <IconButton icon={ScanLine} label={t('rad.openStudy', { study: x.study })} onClick={() => setDialog({ kind: 'study', id: x.id })} />}
                    {x.status === 'scheduled' && canOrder && <IconButton icon={XCircle} label={t('rad.cancelStudy', { study: x.study })} onClick={() => setDialog({ kind: 'cancel', study: x })} />}
                  </div></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {list.length === 0 && (orders.length === 0 ? <Empty icon={ScanLine} tone="violet" title={t('rad.none')} text={t('rad.noneText')} /> : <div className="px-5 py-12 text-center text-sm text-slate-500">{t('rad.noStudies')}</div>)}
      </div>
      {dialog?.kind === 'order' && <OrderDialog onClose={() => setDialog(null)} />}
      {dialog?.kind === 'cancel' && <CancelDialog study={dialog.study} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'study' && <StudyDialog id={dialog.id} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'sheet' && <SheetDialog id={dialog.id} onClose={() => setDialog(null)} />}
    </div>
  )
}

/** demo renderClinical "Critical results" for imaging: unacknowledged critical findings; a doctor acknowledges. */
export function Criticals({ onOpen }: { onOpen: (id: string) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useCriticals()
  const running = useRef(false)
  const list = q.data?.criticals ?? []
  if (!list.length) return null
  const ack = async (id: string) => {
    if (running.current) return
    running.current = true
    try {
      await hospital.post(`/radiology/reports/${id}/ack`, {})
      toast(t('lab.acked'), '', 'emerald', Check)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      running.current = false
      void qc.invalidateQueries({ queryKey: ['rad', 'critical'] })
    }
  }
  return (
    <div className={CARD}>
      <CardHead title={t('rad.criticalTitle')} sub={t('lab.criticalSub')} />
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {list.map((c) => (
          <li key={c.reportId} className="flex items-center gap-3 px-5 py-3">
            <span className={`grid h-9 w-9 place-items-center rounded-xl ${TONES.rose}`}><ScanLine className="h-4 w-4" /></span>
            <div className="min-w-0 flex-1"><p className="truncate text-sm font-medium">{c.order.patient.name} · {t(`rad.mod.${c.order.modality}`)} {c.order.study}</p><p className="truncate text-xs text-slate-500">{c.impression}</p></div>
            <IconButton icon={ArrowRight} label={t('rad.openStudy', { study: c.order.study })} onClick={() => onOpen(c.order.id)} />
            {q.data?.canAck && <Button kind="soft" size="h-8 px-3" onClick={() => void ack(c.reportId)}>{t('lab.ack')}</Button>}
          </li>
        ))}
      </ul>
    </div>
  )
}
