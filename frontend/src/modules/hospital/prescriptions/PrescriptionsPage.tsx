import { Camera, Eye, FileText, Plus, ScanLine, Search, Send, Upload } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Tile } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES, initials } from '../../../ui/styles.ts'
import { can, useHospital, useMe, type Me } from '../session.ts'
import { RxDialog, RxView, UploadDialog } from './dialogs.tsx'
import { SendDialog } from './SendDialog.tsx'
import { useRxList, type Rx } from './rx.ts'

type Kind = 'all' | 'typed' | 'scan'
type Dialog = { kind: 'new' } | { kind: 'upload'; camera: boolean } | { kind: 'view'; id: string } | { kind: 'send'; rx: Rx } | null

/** demo pages-care renderRx. */
export default function PrescriptionsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.prescriptions')]]
  if (!can(me, 'prescription:read')) return <Page title={t('hshell.prescriptions')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.prescriptions')} sub={t('rx.sub')} crumbs={crumbs}><Loaded me={me} /></Page>
}

function Loaded({ me }: { me: Me }) {
  const { t } = useTranslation()
  const mine = can(me, 'prescription:write') && !me.user.admin
  const q = useRxList(mine)
  const [needle, setNeedle] = useState('')
  const [kind, setKind] = useState<Kind>('all')
  const [dialog, setDialog] = useState<Dialog>(null)
  const all = useMemo(() => {
    const n = needle.trim().toLowerCase()
    return (q.data?.prescriptions ?? []).filter((r) => !n || [r.patient.name, r.patient.mrn, r.number, r.diagnosis].some((v) => v.toLowerCase().includes(n)))
  }, [q.data, needle])
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  const list = all.filter((r) => kind === 'all' || r.kind === kind)
  const { canWrite, canUpload } = q.data
  const th = 'px-3 py-3 font-semibold'
  return (
    <div className="fade-in space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={FileText} tone="teal" label={t(mine ? 'rx.tiles.mine' : 'rx.tiles.all')} value={all.length} />
        <Tile icon={ScanLine} tone="violet" label={t('rx.tiles.scan')} value={all.filter((r) => r.kind === 'scan').length} />
        <Tile icon={FileText} tone="sky" label={t('rx.tiles.typed')} value={all.filter((r) => r.kind === 'typed').length} />
        <Tile icon={Eye} tone="emerald" label={t('rx.tiles.patients')} value={new Set(all.map((r) => r.patient.id)).size} />
      </div>
      {canUpload && (
        <div className={`${CARD} flex flex-wrap items-center gap-4 border-violet-200 bg-gradient-to-r from-violet-50 to-white p-4 dark:border-violet-500/20 dark:from-violet-500/10 dark:to-slate-900`}>
          <span className="grid h-11 w-11 place-items-center rounded-xl bg-violet-600 text-white"><Camera className="h-5 w-5" /></span>
          <div className="min-w-[200px] flex-1"><p className="font-semibold">{t('rx.paperTitle')}</p><p className="text-sm text-slate-500">{t('rx.paperText')}</p></div>
          <Button kind="primary" icon={Camera} size="h-10 px-4" onClick={() => setDialog({ kind: 'upload', camera: true })}>{t('rx.takePhoto')}</Button>
          <Button icon={Upload} size="h-10 px-4" onClick={() => setDialog({ kind: 'upload', camera: false })}>{t('rx.uploadFile')}</Button>
        </div>
      )}
      <div className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input type="search" value={needle} onChange={(e) => setNeedle(e.target.value)} placeholder={t('rx.search')} className="adm-select w-full !pl-9" aria-label={t('rx.searchLabel')} maxLength={100} />
          </div>
          <Segmented label={t('rx.kind')} value={kind} onChange={setKind} options={[['all', `${t('rx.kinds.all')} ${all.length}`], ['typed', `${t('rx.kinds.typed')} ${all.filter((r) => r.kind === 'typed').length}`], ['scan', `${t('rx.kinds.scan')} ${all.filter((r) => r.kind === 'scan').length}`]]} />
          <span className="flex-1" />
          {canWrite && <Button kind="primary" icon={Plus} onClick={() => setDialog({ kind: 'new' })}>{t('rx.new')}</Button>}
        </div>
        <div className="relative overflow-x-auto thin-scroll">
          <table className="w-full min-w-[820px] text-left text-sm">
            <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-100 dark:border-slate-800">
                <th className="px-5 py-3 font-semibold">{t('rx.col.rx')}</th><th className={th}>{t('rx.col.patient')}</th><th className={th}>{t('rx.col.dx')}</th>
                <th className={th}>{t('rx.col.medicines')}</th><th className={th}>{t('rx.col.status')}</th><th className="px-5 py-3"><span className="sr-only">{t('rx.col.actions')}</span></th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
              {list.map((r) => <Row key={r.id} r={r} onView={() => setDialog({ kind: 'view', id: r.id })} onSend={'dispense' in me.modules && r.status === 'issued' ? () => setDialog({ kind: 'send', rx: r }) : undefined} />)}
            </tbody>
          </table>
        </div>
        {list.length === 0 && (all.length === 0 && !needle
          ? <Empty icon={FileText} tone="teal" title={t('rx.none')} text={t('rx.noneText')} />
          : <div className="px-5 py-12 text-center text-sm text-slate-500">{t(kind === 'scan' ? 'rx.noScans' : 'rx.noMatch')}</div>)}
        <div className="border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800 dark:text-slate-400">{t('rx.lastDays')}</div>
      </div>
      {dialog?.kind === 'new' && <RxDialog onClose={() => setDialog(null)} onIssued={(id) => setDialog({ kind: 'view', id })} />}
      {dialog?.kind === 'upload' && <UploadDialog camera={dialog.camera} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'view' && <RxView id={dialog.id} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'send' && <SendDialog rx={dialog.rx} onClose={() => setDialog(null)} />}
    </div>
  )
}

function Row({ r, onView, onSend }: { r: Rx; onView: () => void; onSend?: () => void }) {
  const { t } = useTranslation()
  return (
    <tr className="hover:bg-slate-50 dark:hover:bg-slate-800/40">
      <td className="px-5 py-3"><span className="font-mono text-xs font-semibold">{r.number}</span><span className="block text-xs text-slate-500">{fmtDate(r.createdAt.slice(0, 10))} · {r.doctor}</span></td>
      <td className="px-3 py-3"><div className="flex items-center gap-2.5"><span className={`grid h-8 w-8 shrink-0 place-items-center rounded-full text-[11px] font-bold ${TONES.sky}`}>{initials(r.patient.name)}</span>
        <div className="min-w-0"><p className="truncate font-medium">{r.patient.name}</p><p className="text-xs text-slate-500">{r.patient.mrn}</p></div></div></td>
      <td className="max-w-[220px] truncate px-3 py-3">{r.diagnosis || '—'}</td>
      <td className="px-3 py-3">{r.kind === 'scan'
        ? <span className="text-xs"><span className="block font-medium text-violet-700 dark:text-violet-300">{t('rx.scanned')}</span><span className="text-slate-400">{t('rx.pagesN', { count: r.pages })}</span></span>
        : <>{r.lines.map((l) => l.drug.split(' ')[0]).join(', ')}<span className="block text-xs text-slate-400">{t('rx.itemsN', { count: r.lines.length })}</span></>}</td>
      <td className="px-3 py-3"><Badge tone={r.status === 'dispensed' ? 'emerald' : r.status === 'sent' ? 'sky' : 'slate'}>{t(`rx.status.${r.status}`)}</Badge></td>
      <td className="px-5 py-3"><div className="flex justify-end gap-1">{onSend && <IconButton icon={Send} label={t('rx.sendTo', { number: r.number })} onClick={onSend} />}<IconButton icon={Eye} label={t('rx.preview', { number: r.number })} onClick={onView} /></div></td>
    </tr>
  )
}
