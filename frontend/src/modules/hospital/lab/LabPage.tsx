import { useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Barcode, Check, CircleX, Cog, FileText, FlaskRound, PackageMinus, PenLine, Plus, Search, Settings2, TestTube, TriangleAlert, X, XCircle, Zap } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { fmtDateTime } from '../../../lib/date.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, CardHead } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { BAR, CARD, TONES, initials } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe } from '../session.ts'
import { canUse } from '../department/department.ts'
import { UseDialog } from '../department/dialogs.tsx'
import { CancelDialog, LabelDialog, OrderDialog } from './dialogs.tsx'
import { ReportDialog, ResultsDialog } from './results.tsx'
import { STAGES, TONE, labelsOf, matches, refreshLab, sortWork, useCriticals, useWorklist, type Item, type Label, type Status } from './lab.ts'

/** demo pages-care renderLab. Results, verification and reports (the last two stages' buttons) come with 19b. */
export default function LabPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.lab')]]
  if (!can(me, 'lab:read')) return <Page title={t('hshell.lab')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.lab')} sub={t('lab.sub')} crumbs={crumbs}
    actions={can(me, 'lab:setup') ? <Link to="/lab/tests" className="inline-flex h-9 items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 text-sm font-semibold text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"><Settings2 className="h-4 w-4" />{t('hshell.labTests')}</Link> : undefined}>
    <Loaded /></Page>
}

export function StatusBadge({ status }: { status: Status }) {
  const { t } = useTranslation()
  return <Badge tone={TONE[status]}>{t(`lab.status.${status}`)}</Badge>
}

function Loaded() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useWorklist()
  const me = useMe()
  const usesItems = canUse(me)
  const verifier = can(me, 'lab:verify')
  const [stage, setStage] = useState<Status | 'all'>('all')
  const [needle, setNeedle] = useState('')
  const [busy, setBusy] = useState('')
  // The state lags a fast second click; the ref doesn't.
  const running = useRef(false)
  const [dialog, setDialog] = useState<{ kind: 'order' } | { kind: 'cancel'; item: Item } | { kind: 'labels'; labels: Label[] } | { kind: 'results'; id: string } | { kind: 'report'; order: string } | { kind: 'use'; item?: Item } | null>(null)
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const { items, canWork, canOrder } = q.data
  const list = sortWork(items.filter((x) => (stage === 'all' || x.status === stage) && matches(x, needle)))
  const n = (s: Status) => items.filter((x) => x.status === s).length
  const waiting = labelsOf(items.filter((x) => x.status === 'collected'))

  const step = async (x: Item, what: 'collect' | 'start') => {
    if (running.current) return
    running.current = true
    setBusy(x.id)
    try {
      if (what === 'collect') {
        const label = await hospital.post<Label>(`/lab/items/${x.id}/collect`, {})
        toast(t('lab.collected'), t('lab.collectedText', { sample: label.sample, count: label.tests.length }), 'sky', TestTube)
        setDialog({ kind: 'labels', labels: [label] })
      } else {
        await hospital.post(`/lab/items/${x.id}/start`, {})
        toast(t('lab.processing'), t('lab.processingText', { test: x.name }), 'violet', Cog)
      }
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      running.current = false
      setBusy('')
      refreshLab(qc)
    }
  }
  const next = (x: Item) => {
    if (x.status === 'ordered' && canWork) return <Button kind="soft" size="h-8 px-3" disabled={!!busy} onClick={() => void step(x, 'collect')}>{t('lab.next.ordered')}</Button>
    if (x.status === 'collected' && canWork) return <Button kind="soft" size="h-8 px-3" disabled={!!busy} onClick={() => void step(x, 'start')}>{t('lab.next.collected')}</Button>
    if (x.status === 'processing' && canWork) return <Button kind="soft" size="h-8 px-3" onClick={() => setDialog({ kind: 'results', id: x.id })}>{t('lab.next.processing')}</Button>
    if (x.status === 'review' && (verifier || canWork)) return <Button kind="soft" size="h-8 px-3" onClick={() => setDialog({ kind: 'results', id: x.id })}>{t(verifier ? 'lab.next.review' : 'lab.next.processing')}</Button>
    return null
  }

  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
        {STAGES.map((s, i) => (
          <button key={s} type="button" className={`${CARD} p-4 text-left transition hover:-translate-y-0.5 ${stage === s ? 'ring-2 ring-teal-500' : ''}`} aria-pressed={stage === s} onClick={() => setStage(stage === s ? 'all' : s)}>
            <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">{i + 1} · {t(`lab.status.${s}`)}</p>
            <p className="mt-1 text-2xl font-bold tabular-nums">{n(s)}</p>
            <div className={`mt-2 h-1 rounded-full ${BAR[TONE[s]]}`} />
          </button>
        ))}
      </div>
      <Criticals onOpen={(id) => setDialog({ kind: 'results', id })} />
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input type="search" value={needle} onChange={(e) => setNeedle(e.target.value)} placeholder={t('lab.search')} className="adm-select w-full !pl-9" aria-label={t('lab.search')} maxLength={60} />
          </div>
          {stage !== 'all' && <Button icon={X} size="h-9 px-3" onClick={() => setStage('all')}>{t('lab.clearFilter')}</Button>}
          <span className="flex-1" />
          {usesItems && <Button icon={PackageMinus} onClick={() => setDialog({ kind: 'use' })}>{t('deptStock.use')}</Button>}
          {canWork && <Button icon={Barcode} disabled={!waiting.length} onClick={() => setDialog({ kind: 'labels', labels: waiting })}>{t('lab.printBarcodes')}</Button>}
          {canOrder && <Button kind="primary" icon={Plus} onClick={() => setDialog({ kind: 'order' })}>{t('lab.newOrder')}</Button>}
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[760px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                {[t('lab.col.order'), t('lab.col.patient'), t('lab.col.test'), t('lab.col.orderedBy'), t('lab.col.status')].map((h, i) => <th key={h} className={`${i ? 'px-3' : 'px-5'} py-3 font-semibold`}>{h}</th>)}
                <th className="px-5 py-3"><span className="sr-only">{t('lab.col.actions')}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {list.map((x) => (
                <tr key={x.id} className={`hover:bg-slate-50 dark:hover:bg-slate-800/40 ${x.status === 'cancelled' ? 'opacity-60' : ''}`}>
                  <td className="px-5 py-3"><span className="font-mono text-xs font-semibold">{x.number}</span><span className="block text-xs text-slate-500">{fmtDateTime(x.orderedAt)}</span></td>
                  <td className="px-3 py-3"><div className="flex items-center gap-3"><span className={`grid h-9 w-9 shrink-0 place-items-center rounded-full text-xs font-bold ${TONES.sky}`}>{initials(x.patient.name)}</span>
                    <div className="min-w-0"><p className="truncate font-medium text-slate-900 dark:text-white">{x.patient.name}</p><p className="truncate text-xs text-slate-500 dark:text-slate-400">{x.patient.mrn}</p></div></div></td>
                  <td className="px-3 py-3"><span className="font-medium">{x.name}</span><span className="block text-xs text-slate-500">{x.section}{x.sampleNumber && <> · <span className="font-mono">{x.sampleNumber}</span></>}</span>
                    {x.note && <span className="block text-xs text-slate-500">{x.note}</span>}
                    {x.status === 'cancelled' && <span className="block text-xs text-rose-600 dark:text-rose-400">{x.cancelReason}</span>}</td>
                  <td className="px-3 py-3">{x.orderedBy ? <>{x.orderedBy}{x.outside && <span className="block text-xs text-slate-500">{t('lab.outside')}</span>}</> : <span className="text-slate-500">{t('lab.selfRequest')}</span>}</td>
                  <td className="px-3 py-3"><div className="flex flex-wrap gap-1"><StatusBadge status={x.status} />{x.priority === 'urgent' && <Badge tone="rose" icon={Zap}>{t('lab.urgent')}</Badge>}{x.critical && <Badge tone="rose" icon={TriangleAlert}>{t('lab.critical')}</Badge>}</div></td>
                  <td className="px-3 py-3 pr-5"><div className="flex justify-end gap-1">
                    {next(x)}
                    {(x.status === 'collected' || x.status === 'processing') && usesItems && <IconButton icon={PackageMinus} label={t('lab.useItems', { patient: x.patient.name })} onClick={() => setDialog({ kind: 'use', item: x })} />}
                    {x.status === 'collected' && canWork && <IconButton icon={Barcode} label={t('lab.reprint', { sample: x.sampleNumber })} onClick={() => setDialog({ kind: 'labels', labels: labelsOf(items.filter((y) => y.sampleNumber === x.sampleNumber)) })} />}
                    {x.status === 'released' && <IconButton icon={FileText} label={t('lab.viewReport', { test: x.name })} onClick={() => setDialog({ kind: 'report', order: x.orderId })} />}
                    {x.status === 'released' && verifier && <IconButton icon={PenLine} label={t('lab.correctTest', { test: x.name })} onClick={() => setDialog({ kind: 'results', id: x.id })} />}
                    {x.status === 'ordered' && canOrder && <IconButton icon={XCircle} label={t('lab.cancelTest', { test: x.name })} onClick={() => setDialog({ kind: 'cancel', item: x })} />}
                  </div></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {list.length === 0 && (items.length === 0
          ? <Empty icon={FlaskRound} tone="violet" title={t('lab.none')} text={t('lab.noneText')} />
          : <div className="px-5 py-12 text-center text-sm text-slate-500">{t('lab.noStage')}</div>)}
      </div>
      {dialog?.kind === 'order' && <OrderDialog onClose={() => setDialog(null)} />}
      {dialog?.kind === 'cancel' && <CancelDialog item={dialog.item} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'labels' && <LabelDialog labels={dialog.labels} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'results' && <ResultsDialog itemId={dialog.id} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'use' && <UseDialog patient={dialog.item?.patient} want={{ kind: 'lab' }} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'report' && <ReportDialog orderId={dialog.order} onClose={() => setDialog(null)} />}
    </div>
  )
}

/** demo pages-care renderClinical "Critical results": unacknowledged ones of the last week; a doctor acknowledges. */
export function Criticals({ onOpen }: { onOpen: (item: string) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const q = useCriticals(true)
  const running = useRef(false)
  const list = q.data?.criticals ?? []
  if (!list.length) return null
  const ack = async (id: string) => {
    if (running.current) return
    running.current = true
    try {
      await hospital.post(`/lab/results/${id}/ack`, {})
      toast(t('lab.acked'), '', 'emerald', Check)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      running.current = false
      void qc.invalidateQueries({ queryKey: ['lab', 'critical'] })
    }
  }
  return (
    <div className={CARD}>
      <CardHead title={t('lab.criticalTitle')} sub={t('lab.criticalSub')} />
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {list.map((c) => (
          <li key={c.resultId} className="flex items-center gap-3 px-5 py-3">
            <span className={`grid h-9 w-9 place-items-center rounded-xl ${TONES.rose}`}><FlaskRound className="h-4 w-4" /></span>
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium">{c.patient.name} · {c.test}</p>
              <p className="truncate text-xs text-slate-500">{c.lines.map((l) => `${l.name} ${l.value} ${l.unit} (${l.flag})`).join(' · ')} · {c.orderedBy || t('lab.selfRequest')} · {t(`lab.status.${c.status}`)}</p>
            </div>
            <IconButton icon={ArrowRight} label={t('lab.openResult', { test: c.test })} onClick={() => onOpen(c.itemId)} />
            {q.data?.canAck && <Button kind="soft" size="h-8 px-3" onClick={() => void ack(c.resultId)}>{t('lab.ack')}</Button>}
          </li>
        ))}
      </ul>
    </div>
  )
}
