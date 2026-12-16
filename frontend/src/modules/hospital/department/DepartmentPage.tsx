import { IndianRupee, Package, PackageCheck, PackageMinus, PackageOpen, PackagePlus, Truck, Undo2, Wallet, Zap } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDateTime } from '../../../lib/date.ts'
import { inr, today } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Table, Tile } from '../../../ui/display.tsx'
import { Field, Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { can, useHospital, useMe } from '../session.ts'
import { REQUEST_TONE, isDept, useDeptPlaces, useReport, useRequests, useUsages, type DeptPlace, type Issue, type ItemRequest, type Usage } from './department.ts'
import { IssueDialog, ReasonDialog, ReceiveIssueDialog, RequestDialog, UseDialog } from './dialogs.tsx'

type Tab = 'mine' | 'queue' | 'use' | 'report'
type Dialog =
  | { kind: 'ask' } | { kind: 'use' } | { kind: 'issue'; request: ItemRequest } | { kind: 'receive'; issue: Issue }
  | { kind: 'close'; request: ItemRequest; how: 'cancel' | 'decline' } | { kind: 'reverse'; usage: Usage }

/** Kit-built (no demo screen): ward and lab requests, the store's issue queue, uses and the usage report. */
export default function DepartmentPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.department')]]
  if (!['item:request', 'item:issue', 'item:use', 'stock:view'].some((p) => can(me, p))) return <Page title={t('hshell.department')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.department')} sub={t('deptStock.sub')} crumbs={crumbs}><Loaded /></Page>
}

function Loaded() {
  const { t } = useTranslation()
  const me = useMe()
  const places = useDeptPlaces()
  const may = { mine: can(me, 'item:request'), queue: can(me, 'item:issue'), use: can(me, 'item:use'), report: can(me, 'stock:view') }
  const requests = useRequests(may.mine || may.queue)
  const tabs = (['queue', 'mine', 'use', 'report'] as Tab[]).filter((x) => may[x])
  const [pick, setTab] = useState<Tab | null>(null)
  const [dialog, setDialog] = useState<Dialog | null>(null)
  if (!places.data) return <div className={CARD}>{places.isError ? <Failed onRetry={() => void places.refetch()} /> : <Loading />}</div>
  const all = places.data.places
  if (!all.some(isDept)) return <div className={CARD}><Empty icon={PackageOpen} tone="teal" title={t('deptStock.noPlaces')} text={t('deptStock.noPlacesText')} /></div>
  const tab = pick ?? tabs[0]!
  const nameOf = (id: string) => all.find((p) => p.id === id)?.name ?? ''
  const list = requests.data?.requests ?? []
  const side = (perm: string, key: 'placeId' | 'fromId') => list.filter((r) => all.find((p) => p.id === r[key])?.can.includes(perm))
  const mine = side('item:request', 'placeId'), queue = side('item:issue', 'fromId')
  const waiting = (rs: ItemRequest[]) => rs.filter((r) => r.status === 'open' || r.status === 'partial').length
  const counts: Record<Tab, number | undefined> = { mine: mine.reduce((n, r) => n + r.issues.filter((i) => !i.received).length, 0), queue: waiting(queue), use: undefined, report: undefined }
  return (
    <div className="fade-in space-y-5">
      <div className="flex flex-wrap items-center gap-2">
        <div className="thin-scroll max-w-full overflow-x-auto">
          <Segmented label={t('deptStock.tabs')} value={tab} onChange={setTab} options={tabs.map((x): [Tab, string, number?] => [x, t(`deptStock.tab.${x}`), counts[x]])} />
        </div>
        <span className="flex-1" />
        {may.mine && <Button icon={PackagePlus} onClick={() => setDialog({ kind: 'ask' })}>{t('deptStock.ask')}</Button>}
        {may.use && <Button kind="primary" icon={PackageMinus} onClick={() => setDialog({ kind: 'use' })}>{t('deptStock.use')}</Button>}
      </div>
      {tab === 'report' ? <Report nameOf={nameOf} />
        : tab === 'use' ? <Uses places={all} nameOf={nameOf} onReverse={(usage) => setDialog({ kind: 'reverse', usage })} />
          : !requests.data ? <div className={CARD}>{requests.isError ? <Failed onRetry={() => void requests.refetch()} /> : <Loading />}</div>
            : <Requests rows={tab === 'mine' ? mine : queue} store={tab === 'queue'} nameOf={nameOf} open={setDialog} />}
      {dialog?.kind === 'ask' && <RequestDialog places={all} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'use' && <UseDialog onClose={() => setDialog(null)} />}
      {dialog?.kind === 'issue' && <IssueDialog request={dialog.request} place={nameOf(dialog.request.placeId)} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'receive' && <ReceiveIssueDialog issue={dialog.issue} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'close' && <ReasonDialog title={t(dialog.how === 'cancel' ? 'deptStock.cancelTitle' : 'deptStock.declineTitle', { number: dialog.request.number })} done={t('deptStock.closed')}
        ok={t(dialog.how === 'cancel' ? 'deptStock.cancel' : dialog.request.status === 'partial' ? 'deptStock.closeRest' : 'deptStock.decline')} path={`/department/requests/${dialog.request.id}/${dialog.how}`} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'reverse' && <ReasonDialog title={t('deptStock.reverse', { number: dialog.usage.number })} text={t('deptStock.reverseText')} ok={t('deptStock.reverseOk')} done={t('deptStock.reversedDone')}
        path={`/department/usages/${dialog.usage.id}/reverse`} onClose={() => setDialog(null)} />}
    </div>
  )
}

function Requests({ rows, store, nameOf, open }: { rows: ItemRequest[]; store: boolean; nameOf: (id: string) => string; open: (d: Dialog) => void }) {
  const { t } = useTranslation()
  if (!rows.length) return <div className={CARD}><Empty icon={PackageOpen} title={t(store ? 'deptStock.noneQueue' : 'deptStock.noneMine')} text={t(store ? 'deptStock.noneQueueText' : 'deptStock.noneMineText')} /></div>
  return (
    <div className={CARD}>
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {rows.map((r) => {
          const live = r.status === 'open' || r.status === 'partial'
          return (
            <li key={r.id} className={`flex flex-wrap items-start gap-3 px-5 py-4 ${live || r.issues.some((i) => !i.received) ? '' : 'opacity-70'}`}>
              <div className="min-w-[220px] flex-1">
                <p className="flex flex-wrap items-center gap-2"><span className="font-mono text-xs font-semibold">{r.number}</span><Badge tone={REQUEST_TONE[r.status]}>{t(`deptStock.status.${r.status}`)}</Badge>
                  {r.urgent && <Badge tone="rose" icon={Zap}>{t('deptStock.urgent')}</Badge>}</p>
                <p className="mt-1 text-sm font-medium">{nameOf(r.fromId)} → {nameOf(r.placeId)} <span className="text-xs font-normal text-slate-500">{r.by} · {fmtDateTime(r.at)}</span></p>
                <ul className="mt-1 text-xs text-slate-600 dark:text-slate-300">
                  {r.lines.map((l) => <li key={l.itemId}>{l.item} · {r.status === 'open' ? t('deptStock.asked', { n: l.qty, unit: l.unit }) : t('deptStock.issued', { n: l.issued, of: l.qty, unit: l.unit })}</li>)}
                </ul>
                {r.note && <p className="mt-1 text-xs text-slate-500">{r.note}</p>}
                {r.closeReason && <p className="mt-1 text-xs text-rose-600 dark:text-rose-400">{r.closeReason}</p>}
                {r.issues.map((i) => (
                  <p key={i.id} className="mt-2 flex flex-wrap items-center gap-2 text-xs"><Badge tone={i.received ? 'emerald' : 'sky'} icon={i.received ? PackageCheck : Truck}>{t(i.received ? 'deptStock.received' : 'deptStock.arriving', { number: i.number })}</Badge>
                    {!store && !i.received && <Button kind="soft" size="h-8 px-3" onClick={() => open({ kind: 'receive', issue: i })}>{t('deptStock.receive')}</Button>}</p>
                ))}
              </div>
              {live && <div className="flex gap-2">
                {store && <Button size="h-8 px-3" onClick={() => open({ kind: 'close', request: r, how: 'decline' })}>{t(r.status === 'partial' ? 'deptStock.closeRest' : 'deptStock.decline')}</Button>}
                {store && <Button kind="primary" size="h-8 px-3" icon={PackageCheck} onClick={() => open({ kind: 'issue', request: r })}>{t('deptStock.issue')}</Button>}
                {!store && r.status === 'open' && <Button size="h-8 px-3" onClick={() => open({ kind: 'close', request: r, how: 'cancel' })}>{t('deptStock.cancel')}</Button>}
              </div>}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

const itemsText = (u: Usage) => u.lines.map((l) => `${l.item} × ${l.qty}`).join(', ')
const chargedOf = (u: Usage) => u.lines.reduce((n, l) => n + l.chargePaise, 0)

function Uses({ places, nameOf, onReverse }: { places: DeptPlace[]; nameOf: (id: string) => string; onReverse: (u: Usage) => void }) {
  const { t } = useTranslation()
  const [place, setPlace] = useState('')
  const q = useUsages({ place })
  const mine = places.filter((p) => p.can.includes('item:use'))
  if (!q.data) return <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>
  return (
    <div className={CARD}>
      {mine.length > 1 && <div className="border-b border-slate-100 px-4 py-3 dark:border-slate-800">
        <select className="adm-select" value={place} onChange={(e) => setPlace(e.target.value)} aria-label={t('deptStock.department')}>
          <option value="">{t('deptStock.allDepts')}</option>{mine.map((p) => <option key={p.id} value={p.id}>{p.name} · {p.branch}</option>)}</select></div>}
      {q.data.usages.length === 0 ? <Empty icon={PackageMinus} title={t('deptStock.noneUsed')} text={t('deptStock.noneUsedText')} />
        : <Table rows={q.data.usages} rowKey={(u) => u.id} minWidth="760px" rowClass={(u) => (u.reversed ? 'opacity-60' : '')} columns={[
          { head: t('deptStock.col.at'), cell: (u) => <><span className="font-mono text-xs font-semibold">{u.number}</span><span className="block text-xs text-slate-500">{fmtDateTime(u.at)}</span></> },
          { head: t('deptStock.col.who'), cell: (u) => <><span className="font-medium">{u.patientId ? u.patient || t('deptStock.patient') : t('deptStock.deptUse')}</span><span className="block text-xs text-slate-500">{u.mrn && `${u.mrn} · `}{nameOf(u.placeId)}</span></> },
          { head: t('deptStock.col.items'), cell: (u) => <>{itemsText(u)}{u.note && <span className="block text-xs text-slate-500">{u.note}</span>}{u.reversed && <span className="block text-xs text-rose-600 dark:text-rose-400">{t('deptStock.reversed')}: {u.reverseReason}</span>}</> },
          { head: t('deptStock.col.charged'), cell: (u) => <span className="tabular-nums">{chargedOf(u) ? inr(chargedOf(u)) : '—'}</span> },
          { head: t('deptStock.col.by'), cell: (u) => u.by },
          { head: t('deptStock.col.actions'), cell: (u) => !u.reversed && <IconButton icon={Undo2} label={t('deptStock.reverse', { number: u.number })} onClick={() => onReverse(u)} /> },
        ]} />}
    </div>
  )
}

function Report({ nameOf }: { nameOf: (id: string) => string }) {
  const { t } = useTranslation()
  const [from, setFrom] = useState(() => `${today().slice(0, 8)}01`)
  const [to, setTo] = useState(today)
  const q = useReport(from, to)
  const rows = q.data?.rows ?? []
  const sum = (k: 'costPaise' | 'chargedPaise') => rows.reduce((n, r) => n + r[k], 0)
  return (
    <div className="space-y-5">
      <div className="grid gap-3 sm:grid-cols-3">
        <Tile icon={Wallet} tone="violet" label={t('deptStock.tiles.cost')} value={inr(sum('costPaise'))} />
        <Tile icon={IndianRupee} tone="teal" label={t('deptStock.tiles.charged')} value={inr(sum('chargedPaise'))} />
        <Tile icon={Package} tone="sky" label={t('deptStock.tiles.items')} value={new Set(rows.map((r) => r.itemId)).size} />
      </div>
      <div className={CARD}>
        <div className="grid max-w-md grid-cols-2 gap-3 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <Field type="date" label={t('deptStock.reportFrom')} value={from} max={today()} onChange={(e) => setFrom(e.target.value)} />
          <Field type="date" label={t('deptStock.reportTo')} value={to} max={today()} onChange={(e) => setTo(e.target.value)} error={from > to ? t('deptStock.err.days') : undefined} />
        </div>
        {q.isError ? <Failed onRetry={() => void q.refetch()} /> : !q.data ? <Loading />
          : rows.length === 0 ? <p className="px-5 py-12 text-center text-sm text-slate-500">{t('deptStock.noReport')}</p>
            : <Table rows={rows} rowKey={(r) => r.placeId + r.itemId} minWidth="680px" columns={[
              { head: t('deptStock.col.dept'), cell: (r) => nameOf(r.placeId) },
              { head: t('deptStock.col.item'), cell: (r) => <span className="font-medium">{r.item}</span> },
              { head: t('deptStock.col.qty'), cell: (r) => <span className="tabular-nums">{r.qty} {r.unit}</span> },
              { head: t('deptStock.col.onPatients'), cell: (r) => <span className="tabular-nums">{r.onPatients}</span> },
              { head: t('deptStock.col.cost'), cell: (r) => <span className="tabular-nums">{inr(r.costPaise)}</span> },
              { head: t('deptStock.col.charged'), cell: (r) => <span className="tabular-nums">{inr(r.chargedPaise)}</span> },
            ]} />}
      </div>
    </div>
  )
}
