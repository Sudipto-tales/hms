import { Clock, Download, Eye, FileCheck, FlaskRound, Hourglass, ScanLine, Stethoscope } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../lib/date.ts'
import { Button } from '../../ui/Button.tsx'
import { Badge, Card, Note } from '../../ui/display.tsx'
import { Empty } from '../../ui/states.tsx'
import { TONES } from '../../ui/styles.ts'
import type { Report } from '../hospital/lab/lab.ts'
import { ReportSheet } from '../hospital/lab/results.tsx'
import { SheetView } from '../hospital/radiology/dialogs.tsx'
import type { Sheet } from '../hospital/radiology/rad.ts'
import { Loaded, PortalPage, SheetDialog } from './parts.tsx'
import { useHas, useItem, useLab, useScans } from './portal.ts'

type Row = { kind: 'lab' | 'scans'; id: string; title: string; number: string; by: string; at: string; ready: boolean; pending: string[] }

/** demo pages-people renderMyReports, with the imaging reports in the same list. */
export default function ReportsPage() {
  const { t } = useTranslation()
  const labOn = useHas('lab'), scansOn = useHas('radiology')
  const lab = useLab(labOn), scans = useScans(scansOn)
  const [open, setOpen] = useState<{ row: Row; print: boolean } | null>(null)
  // One list, but a lab that is paused must not hide the scans.
  const parts = [labOn && lab, scansOn && scans].filter((q) => !!q)
  const rows: Row[] = [
    ...(lab.data?.orders ?? []).map((o): Row => ({ kind: 'lab', id: o.id, title: (o.ready.length ? o.ready : o.pending).join(', '), number: o.number, by: o.orderedBy, at: o.orderedAt, ready: o.ready.length > 0, pending: o.ready.length ? o.pending : [] })),
    ...(scans.data?.studies ?? []).map((s): Row => ({ kind: 'scans', id: s.id, title: `${t(`rad.mod.${s.modality}`)} · ${s.study}`, number: s.number, by: s.orderedBy, at: s.orderedAt, ready: s.ready, pending: [] })),
  ].sort((a, b) => b.at.localeCompare(a.at))
  const settled = parts.every((q) => q.data)
  return (
    <PortalPage title={t('portal.nav.reports')} sub={t('portal.reportsSub')}>
      <Card>
        {rows.length > 0 && <ul className="divide-y divide-slate-100 dark:divide-slate-800">
          {rows.map((r) => (
            <li key={r.id} className="flex flex-wrap items-center gap-4 px-5 py-4">
              <span className={`grid h-10 w-10 place-items-center rounded-xl ${TONES[r.ready ? 'emerald' : 'amber']}`}>{r.ready ? <FileCheck className="h-4 w-4" /> : <Hourglass className="h-4 w-4" />}</span>
              <div className="min-w-[160px] flex-1"><p className="font-semibold">{r.title}</p><p className="text-xs text-slate-500">{[r.number, r.by, fmtDate(r.at)].filter(Boolean).join(' · ')}</p>
                {r.pending.length > 0 && <p className="text-xs text-amber-700 dark:text-amber-300">{t('portal.alsoPending', { tests: r.pending.join(', ') })}</p>}</div>
              {r.ready ? <>
                <Button size="h-8 px-3" icon={Eye} aria-label={t('portal.viewOf', { what: r.number })} onClick={() => setOpen({ row: r, print: false })}>{t('portal.view')}</Button>
                <Button kind="primary" size="h-8 px-3" icon={Download} aria-label={t('portal.downloadOf', { what: r.number })} onClick={() => setOpen({ row: r, print: true })}>{t('portal.download')}</Button>
              </> : <Badge tone="amber" icon={Clock}>{t('portal.inProgress')}</Badge>}
            </li>
          ))}
        </ul>}
        {parts.filter((q) => !q.data).map((q, i) => <Loaded key={i} q={q as typeof lab}>{() => null}</Loaded>)}
        {settled && rows.length === 0 && <Empty icon={FlaskRound} title={t('portal.noReports')} text={t('portal.noReportsText')} />}
      </Card>
      {open?.row.kind === 'lab' && <LabDialog row={open.row} print={open.print} onClose={() => setOpen(null)} />}
      {open?.row.kind === 'scans' && <ScanDialog row={open.row} print={open.print} onClose={() => setOpen(null)} />}
    </PortalPage>
  )
}

type DialogProps = { row: Row; print: boolean; onClose: () => void }

function LabDialog({ row, print, onClose }: DialogProps) {
  const { t } = useTranslation()
  const q = useItem<Report>(`lab/${row.id}`)
  return (
    <SheetDialog q={q} title={row.title} icon={FlaskRound} print={print} onClose={onClose}
      extra={<div className="mr-auto max-w-md text-left"><Note tone="sky" icon={Stethoscope}>{t('portal.valuesNote')}</Note></div>}>
      {(r) => <ReportSheet r={r} />}
    </SheetDialog>
  )
}

function ScanDialog({ row, print, onClose }: DialogProps) {
  const q = useItem<Sheet>(`scans/${row.id}`)
  return <SheetDialog q={q} title={row.title} icon={ScanLine} print={print} onClose={onClose}>{(s) => <SheetView s={s} />}</SheetDialog>
}
