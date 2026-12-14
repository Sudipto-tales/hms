import { useQueryClient } from '@tanstack/react-query'
import { ArrowLeftRight, Boxes, CalendarX, CircleCheck, CircleX, ClipboardCheck, ClipboardList, PackageCheck, Package, PackagePlus, PackageX, Search, SearchCheck, SlidersHorizontal, Store, Trash2, TriangleAlert, Truck, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate, fmtDateTime } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { useDebounced } from '../../../lib/useDebounced.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Note, Tile } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { SCH } from '../items/items.ts'
import { can, useHospital, useMe } from '../session.ts'
import { AdjustDialog, CountDialog, DecideDialog, OutDialog, ReceiveDialog, RecallDialog, ReorderDialog, TakeDialog, TransferDialog } from './dialogs.tsx'
import {
  MOVE_KINDS, MOVE_TONE, bandOf, daysTo, levelOf, mmyy, packsText, paiseOfE4, refreshStock, suggest, useAdjustments, useLedger, usePlaces, useStock, useTransfers, valueOf,
  type Adjustment, type BatchStock, type ItemStock, type Level, type MoveKind, type Place, type Stock, type Transfer,
} from './stock.ts'

type Tab = 'items' | 'expiry' | 'reorder' | 'ledger' | 'count' | 'transfers' | 'approvals'
const STAT: Record<Level, ['rose' | 'amber' | 'emerald', 'stock.stat.out' | 'stock.stat.low' | 'stock.stat.ok']> = { out: ['rose', 'stock.stat.out'], low: ['amber', 'stock.stat.low'], ok: ['emerald', 'stock.stat.ok'] }
const td0 = 'px-5 py-3', td = 'px-3 py-3', thc = 'px-3 py-3 font-semibold'

/** demo pages-shop renderStock, for any stock place (store, pharmacy, ward, lab). */
export default function StockPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.stock')]]
  if (!can(me, 'stock:view')) return <Page title={t('hshell.stock')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  return <Page title={t('hshell.stock')} sub={t('stock.sub')} crumbs={crumbs}><Loaded /></Page>
}

export type Dialog =
  | { kind: 'receive'; itemId?: string } | { kind: 'transfer'; itemId?: string } | { kind: 'adjust'; itemId?: string }
  | { kind: 'out'; batch: BatchStock; how: 'return' | 'write_off' } | { kind: 'take'; transfer: Transfer } | { kind: 'reorder'; item: ItemStock }
  | { kind: 'count'; lines: { batch: BatchStock; counted: number }[] } | { kind: 'decide'; adjustment: Adjustment } | { kind: 'recall' }

function Loaded() {
  const { t } = useTranslation()
  const me = useMe()
  const places = usePlaces()
  const [pick, setPick] = useState('')
  const list = (places.data?.places ?? []).filter((p) => p.can.includes('stock:view') && p.active)
  const place = list.find((p) => p.id === pick) ?? list.find((p) => p.branchId === me.branch) ?? list[0]
  const stock = useStock(place?.id ?? '')
  const [tab, setTab] = useState<Tab>('items')
  const [dialog, setDialog] = useState<Dialog | null>(null)
  if (!places.data) return <div className={CARD}>{places.isError ? <Failed onRetry={() => void places.refetch()} /> : <Loading />}</div>
  if (!place) return <div className={CARD}><Empty icon={Store} tone="teal" title={t('stock.noPlaces')} text={t(can(me, 'item:manage') ? 'stock.noPlacesText' : 'stock.noPlacesView')} /></div>
  if (!stock.data) return <div className={CARD}>{stock.isError ? <Failed onRetry={() => void stock.refetch()} /> : <Loading />}</div>
  const s = stock.data
  const may = (perm: string) => place.can.includes(perm)
  const value = valueOf(s.batches)
  const levels = s.items.map((x) => levelOf(x))
  const low = s.items.filter((_, i) => levels[i] !== 'ok'), out = levels.filter((l) => l === 'out').length
  const live = s.batches.filter((b) => !b.expired)
  const soon = live.filter((b) => { const d = daysTo(b.expiry, s.today); return d !== null && d <= 90 }), dead = s.batches.filter((b) => b.expired)
  const inStock = s.items.filter((x) => x.qty > 0).length
  const others = list.filter((p) => p.id !== place.id)

  return (
    <div className="fade-in space-y-5">
      <div className="flex flex-wrap items-center gap-2">
        {list.length > 1
          ? <select className="adm-select" value={place.id} onChange={(e) => setPick(e.target.value)} aria-label={t('stock.place')}>
              {list.map((p) => <option key={p.id} value={p.id}>{p.name} · {p.branch}</option>)}
            </select>
          : <span className="inline-flex items-center gap-1.5 rounded-xl bg-emerald-50 px-3 py-2 text-xs font-semibold text-emerald-700 dark:bg-emerald-500/10 dark:text-emerald-300"><Store className="h-3.5 w-3.5" />{place.name}</span>}
        <span className="flex-1" />
        <Button icon={SearchCheck} onClick={() => setDialog({ kind: 'recall' })}>{t('stock.recall')}</Button>
        {may('stock:transfer') && others.length > 0 && <Button icon={ArrowLeftRight} onClick={() => setDialog({ kind: 'transfer' })}>{t('stock.transfer')}</Button>}
        {may('stock:adjust') && <Button icon={SlidersHorizontal} onClick={() => setDialog({ kind: 'adjust' })}>{t('stock.adjust')}</Button>}
        {may('stock:receive') && <Button kind="primary" icon={PackagePlus} onClick={() => setDialog({ kind: 'receive' })}>{t('stock.receive')}</Button>}
      </div>
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={Boxes} tone="emerald" label={t('stock.tiles.value')} value={inr(value.cost)} sub={`MRP ${inr(value.mrp)}`} />
        <Tile icon={Package} tone="sky" label={t('stock.tiles.items')} value={<>{inStock}<span className="text-sm font-medium text-slate-400"> / {s.items.length}</span></>} />
        <Tile icon={PackageX} tone={low.length ? 'rose' : 'slate'} label={t('stock.tiles.low')} value={low.length} sub={out ? t('stock.nOut', { n: out }) : ''} />
        <Tile icon={CalendarX} tone={soon.length || dead.length ? 'amber' : 'slate'} label={t('stock.tiles.expiring')} value={soon.length} sub={dead.length ? t('stock.nExpired', { n: dead.length }) : ''} />
      </div>
      {dead.length > 0 && (
        <Note tone="rose" icon={CalendarX}>
          <b>{t('stock.deadTitle', { count: dead.length })}</b> ({dead.map((b) => `${s.items.find((x) => x.id === b.itemId)?.name ?? ''} ${b.no}`).join(', ')}). {t('stock.deadText')}{' '}
          <button type="button" className="font-semibold underline" onClick={() => setTab('expiry')}>{t('stock.openExpiry')}</button>
        </Note>
      )}
      <Tabs place={place} stock={s} tab={tab} setTab={setTab} low={low} soon={soon.length + dead.length} open={setDialog} />
      {dialog && <Dialogs dialog={dialog} place={place} places={list} stock={s} onClose={() => setDialog(null)} />}
    </div>
  )
}

function Dialogs({ dialog: d, place, places, stock, onClose }: { dialog: Dialog; place: Place; places: Place[]; stock: Stock; onClose: () => void }) {
  switch (d.kind) {
    case 'receive': return <ReceiveDialog place={place} items={stock.items} itemId={d.itemId} onClose={onClose} />
    case 'transfer': return <TransferDialog from={place} places={places} stock={stock} itemId={d.itemId} onClose={onClose} />
    case 'adjust': return <AdjustDialog place={place} stock={stock} itemId={d.itemId} onClose={onClose} />
    case 'out': return <OutDialog place={place} batch={d.batch} how={d.how} item={stock.items.find((x) => x.id === d.batch.itemId)} onClose={onClose} />
    case 'take': return <TakeDialog transfer={d.transfer} from={places.find((p) => p.id === d.transfer.fromId)?.name ?? ''} onClose={onClose} />
    case 'reorder': return <ReorderDialog place={place} item={d.item} onClose={onClose} />
    case 'count': return <CountDialog place={place} lines={d.lines} onClose={onClose} />
    case 'decide': return <DecideDialog adjustment={d.adjustment} onClose={onClose} />
    case 'recall': return <RecallDialog onClose={onClose} />
  }
}

type TabsProps = { place: Place; stock: Stock; tab: Tab; setTab: (t: Tab) => void; low: ItemStock[]; soon: number; open: (d: Dialog) => void }

function Tabs({ place, stock, tab, setTab, low, soon, open }: TabsProps) {
  const { t } = useTranslation()
  const [needle, setNeedle] = useState('')
  const [filter, setFilter] = useState<'all' | 'low' | 'rx' | 'otc'>('all')
  const [kind, setKind] = useState<MoveKind | ''>('')
  const transfers = useTransfers(place.id)
  const adjustments = useAdjustments(place.id)
  const incoming = (transfers.data?.transfers ?? []).filter((x) => x.status === 'sent' && x.toId === place.id).length
  const pending = (adjustments.data?.adjustments ?? []).filter((x) => x.status === 'pending').length
  const searchable = tab === 'items' || tab === 'ledger' || tab === 'count'
  return (
    <div className={CARD}>
      <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
        <div className="thin-scroll max-w-full overflow-x-auto">
          <Segmented label={t('stock.tabsLabel')} value={tab} onChange={setTab} options={[
            ['items', t('stock.tab.items'), stock.items.length], ['expiry', t('stock.tab.expiry'), soon], ['reorder', t('stock.tab.reorder'), low.length],
            ['ledger', t('stock.tab.ledger')], ['count', t('stock.tab.count')], ['transfers', t('stock.tab.transfers'), incoming], ['approvals', t('stock.tab.approvals'), pending]]} />
        </div>
        <span className="flex-1" />
        {searchable && (
          <div className="relative min-w-[200px] flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input type="search" value={needle} onChange={(e) => setNeedle(e.target.value)} placeholder={t(tab === 'ledger' ? 'stock.searchLedger' : 'stock.search')}
              className="adm-select w-full !pl-9" aria-label={t('stock.searchLabel')} maxLength={100} />
          </div>
        )}
        {tab === 'items' && <select className="adm-select" value={filter} onChange={(e) => setFilter(e.target.value as typeof filter)} aria-label={t('stock.filter')}>
          {(['all', 'low', 'rx', 'otc'] as const).map((f) => <option key={f} value={f}>{t(`stock.filters.${f}`)}</option>)}
        </select>}
        {tab === 'ledger' && <select className="adm-select" value={kind} onChange={(e) => setKind(e.target.value as MoveKind | '')} aria-label={t('stock.movement')}>
          <option value="">{t('stock.allMoves')}</option>
          {MOVE_KINDS.map((k) => <option key={k} value={k}>{t(`stock.move.${k}`)}</option>)}
        </select>}
      </div>
      {tab === 'items' && <ItemsTab place={place} stock={stock} needle={needle} filter={filter} open={open} />}
      {tab === 'expiry' && <ExpiryTab place={place} stock={stock} open={open} />}
      {tab === 'reorder' && <ReorderTab place={place} low={low} open={open} />}
      {tab === 'ledger' && <LedgerTab place={place} kind={kind} needle={needle} />}
      {tab === 'count' && <CountTab key={place.id} place={place} stock={stock} needle={needle} open={open} />}
      {tab === 'transfers' && <TransfersTab place={place} q={transfers} open={open} />}
      {tab === 'approvals' && <ApprovalsTab q={adjustments} open={open} />}
    </div>
  )
}

const matches = (x: ItemStock, q: string) => !q || [x.name, x.generic, x.manufacturer, x.code].some((s) => s.toLowerCase().includes(q))

/** demo tabItems: items with stock, batches and value. */
function ItemsTab({ place, stock, needle, filter, open }: { place: Place; stock: Stock; needle: string; filter: 'all' | 'low' | 'rx' | 'otc'; open: (d: Dialog) => void }) {
  const { t } = useTranslation()
  const q = useDebounced(needle).trim().toLowerCase()
  const rows = stock.items.filter((x) => matches(x, q) && (filter === 'all' || (filter === 'low' ? levelOf(x) !== 'ok' : filter === 'rx' ? !['otc', 'none'].includes(x.schedule) : x.schedule === 'otc')))
  return (
    <div className="relative overflow-x-auto thin-scroll">
      <table className="w-full min-w-[1040px] text-left text-sm">
        <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
          <tr className="border-b border-slate-100 dark:border-slate-800">
            <th className="px-5 py-3 font-semibold">{t('stock.col.item')}</th><th className={thc}>{t('stock.col.schedule')}</th><th className={thc}>{t('stock.col.batches')}</th>
            <th className={`${thc} text-right`}>{t('stock.col.inStock')}</th><th className={`${thc} text-right`}>{t('stock.col.reorderAt')}</th><th className={`${thc} text-right`}>{t('stock.col.value')}</th>
            <th className={thc}>{t('stock.col.status')}</th><th className="px-5 py-3"><span className="sr-only">{t('stock.col.actions')}</span></th>
          </tr>
        </thead>
        <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
          {rows.map((x) => {
            const bs = stock.batches.filter((b) => b.itemId === x.id && !b.expired), lv = levelOf(x)
            const next = bs.find((b) => b.expiry), d = next ? daysTo(next.expiry, stock.today) : null
            const v = paiseOfE4(bs.reduce((n, b) => n + b.qty * b.costE4, 0))
            return (
              <tr key={x.id} className="hover:bg-slate-50 dark:hover:bg-slate-800/40">
                <td className={td0}><span className="font-medium text-slate-900 dark:text-white">{x.name}</span><span className="block text-xs text-slate-500">{[x.generic, x.manufacturer, x.code].filter(Boolean).join(' · ')}</span></td>
                <td className={td}>{x.schedule === 'none' || x.schedule === 'otc' ? <span className="text-xs text-slate-400">{x.schedule === 'otc' ? 'OTC' : '—'}</span> : <Badge tone={SCH[x.schedule]}>{t(`items.sch.${x.schedule}`)}</Badge>}</td>
                <td className={td}>{bs.length ? <>{bs.length}{next && <span className={`block text-xs ${d !== null && d <= 90 ? 'font-semibold text-amber-600' : 'text-slate-500'}`}>{t('stock.nextExp', { date: mmyy(next.expiry) })}</span>}</> : <span className="text-slate-400">—</span>}</td>
                <td className={`${td} text-right`}><span className="font-semibold tabular-nums">{x.qty}</span><span className="block text-xs text-slate-500">{packsText(x.qty, x) || x.baseUnit}{x.expired > 0 && <> · <span className="text-rose-600">{t('stock.expiredN', { n: x.expired })}</span></>}</span></td>
                <td className={`${td} text-right tabular-nums text-slate-500`}>{x.reorder || '—'}</td>
                <td className={`${td} text-right tabular-nums`}>{inr(v)}</td>
                <td className={td}><Badge tone={STAT[lv][0]}>{t(STAT[lv][1])}</Badge></td>
                <td className="px-3 py-3 pr-5"><div className="flex justify-end gap-1">
                  {place.can.includes('item:manage') && <IconButton icon={SlidersHorizontal} label={t('stock.setReorder', { name: x.name })} onClick={() => open({ kind: 'reorder', item: x })} />}
                  {place.can.includes('stock:receive') && <IconButton icon={PackagePlus} label={t('stock.receiveItem', { name: x.name })} onClick={() => open({ kind: 'receive', itemId: x.id })} />}
                </div></td>
              </tr>
            )
          })}
        </tbody>
      </table>
      {rows.length === 0 && (stock.items.length === 0
        ? <Empty icon={Package} tone="teal" title={t('stock.noItems')} text={t('stock.noItemsText')} />
        : <div className="px-5 py-12 text-center text-sm text-slate-500">{t('stock.noMatch')}</div>)}
    </div>
  )
}

function ExpTag({ b, today }: { b: BatchStock; today: string }) {
  const { t } = useTranslation()
  const band = bandOf(b, today), d = daysTo(b.expiry, today)
  if (band === 'expired') return <Badge tone="rose">{t('stock.expired')}</Badge>
  if (band === 'd30') return <Badge tone="rose">{t('stock.daysLeft', { n: d })}</Badge>
  if (band === 'd90') return <Badge tone="amber">{t('stock.daysLeft', { n: d })}</Badge>
  return null
}

/** demo tabExpiry. */
function ExpiryTab({ place, stock, open }: { place: Place; stock: Stock; open: (d: Dialog) => void }) {
  const { t } = useTranslation()
  const list = stock.batches.filter((b) => { const d = daysTo(b.expiry, stock.today); return d !== null && d <= 90 }).sort((a, b) => (a.expiry ?? '').localeCompare(b.expiry ?? ''))
  const sum = (f: (b: BatchStock) => boolean) => inr(paiseOfE4(list.filter(f).reduce((a, b) => a + b.qty * b.costE4, 0)))
  const name = (b: BatchStock) => stock.items.find((x) => x.id === b.itemId)
  const canOut = place.can.includes('stock:adjust')
  return (
    <>
      <div className="grid grid-cols-3 gap-3 border-b border-slate-100 p-4 text-center dark:border-slate-800">
        {([['stock.band.expired', sum((b) => b.expired), 'bg-rose-50 text-rose-700 dark:bg-rose-500/10 dark:text-rose-300'],
          ['stock.band.d30', sum((b) => bandOf(b, stock.today) === 'd30'), 'bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-300'],
          ['stock.band.d90', sum((b) => bandOf(b, stock.today) === 'd90'), 'bg-sky-50 text-sky-700 dark:bg-sky-500/10 dark:text-sky-300']] as const).map(([l, v, c]) => (
          <div key={l} className={`rounded-xl p-3 ${c}`}><p className="text-lg font-bold tabular-nums">{v}</p><p className="text-xs">{t(l)}</p></div>
        ))}
      </div>
      <div className="relative overflow-x-auto thin-scroll">
        <table className="w-full min-w-[940px] text-left text-sm">
          <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
            <tr className="border-b border-slate-100 dark:border-slate-800">
              <th className="px-5 py-3 font-semibold">{t('stock.col.item')}</th><th className={thc}>{t('stock.col.batch')}</th><th className={thc}>{t('stock.col.expiry')}</th>
              <th className={thc}>{t('stock.col.qty')}</th><th className={`${thc} text-right`}>{t('stock.col.valueCost')}</th><th className={thc}>{t('stock.col.supplier')}</th>
              <th className="px-5 py-3"><span className="sr-only">{t('stock.col.actions')}</span></th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
            {list.map((b) => {
              const x = name(b)
              return (
                <tr key={b.id}>
                  <td className={td0}><span className="font-medium">{x?.name}</span><span className="block text-xs text-slate-500">{x?.manufacturer}</span></td>
                  <td className={td}><span className="font-mono text-xs">{b.no}</span></td>
                  <td className={td}>{b.expiry && fmtDate(b.expiry)} <ExpTag b={b} today={stock.today} /></td>
                  <td className={`${td} tabular-nums`}>{b.qty}<span className="block text-xs text-slate-500">{x && packsText(b.qty, x)}</span></td>
                  <td className={`${td} text-right tabular-nums`}>{inr(paiseOfE4(b.qty * b.costE4))}</td>
                  <td className={td}>{b.supplier || '—'}</td>
                  <td className="px-3 py-3 pr-5">{canOut && <div className="flex justify-end gap-2">
                    <Button size="h-8 px-3" icon={Truck} onClick={() => open({ kind: 'out', batch: b, how: 'return' })}>{t('stock.returnToSupplier')}</Button>
                    <Button size="h-8 px-3" icon={Trash2} onClick={() => open({ kind: 'out', batch: b, how: 'write_off' })}>{t('stock.writeOff')}</Button>
                  </div>}</td>
                </tr>
              )
            })}
          </tbody>
        </table>
        {list.length === 0 && <div className="px-5 py-12 text-center text-sm text-slate-500">{t('stock.noExpiry')}</div>}
      </div>
      <p className="border-t border-slate-100 px-5 py-3 text-xs text-slate-500 dark:border-slate-800">{t('stock.expiryHelp')}</p>
    </>
  )
}

/** demo tabReorder; "Order list" becomes a draft purchase order on the Purchase page. */
function ReorderTab({ place, low, open }: { place: Place; low: ItemStock[]; open: (d: Dialog) => void }) {
  const { t } = useTranslation()
  const list = [...low].sort((a, b) => a.qty - b.qty)
  return (
    <>
      <div className="relative overflow-x-auto thin-scroll">
        <table className="w-full min-w-[900px] text-left text-sm">
          <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
            <tr className="border-b border-slate-100 dark:border-slate-800">
              <th className="px-5 py-3 font-semibold">{t('stock.col.item')}</th><th className={`${thc} text-right`}>{t('stock.col.inStock')}</th>
              <th className={`${thc} text-right`}>{t('stock.col.reorderAt')}</th><th className={thc}>{t('stock.col.suggested')}</th>
              <th className="px-5 py-3"><span className="sr-only">{t('stock.col.actions')}</span></th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
            {list.map((x) => {
              const n = suggest(x)
              return (
                <tr key={x.id}>
                  <td className={td0}><span className="font-medium">{x.name}</span> {x.schedule !== 'otc' && x.schedule !== 'none' && <Badge tone={SCH[x.schedule]}>{t(`items.sch.${x.schedule}`)}</Badge>}<span className="block text-xs text-slate-500">{x.generic}</span></td>
                  <td className={`${td} text-right`}><span className={`font-semibold tabular-nums ${x.qty ? 'text-amber-600' : 'text-rose-600'}`}>{x.qty}</span></td>
                  <td className={`${td} text-right tabular-nums text-slate-500`}>{x.reorder}</td>
                  <td className={td}><b className="tabular-nums">{n}</b><span className="block text-xs text-slate-500">{packsText(n, x)}</span></td>
                  <td className="px-3 py-3 pr-5"><div className="flex justify-end gap-2">
                    {place.can.includes('stock:receive') && <Button kind="soft" size="h-8 px-3" icon={PackagePlus} onClick={() => open({ kind: 'receive', itemId: x.id })}>{t('stock.receiveShort')}</Button>}
                  </div></td>
                </tr>
              )
            })}
          </tbody>
        </table>
        {list.length === 0 && <div className="px-5 py-12 text-center text-sm text-slate-500">{t('stock.allAbove')}</div>}
      </div>
      <div className="flex flex-wrap items-center gap-3 border-t border-slate-100 px-5 py-3 dark:border-slate-800">
        <p className="flex-1 text-xs text-slate-500">{t('stock.reorderHelp')}</p>
        {list.length > 0 && place.can.includes('purchase:create') && (
          <Link to={`/purchase?draft=${place.id}`} className="inline-flex h-9 items-center gap-2 rounded-xl bg-teal-50 px-3 text-sm font-semibold text-teal-700 hover:bg-teal-100 dark:bg-teal-500/10 dark:text-teal-300">
            <ClipboardList className="h-4 w-4" />{t('stock.draftPO')}
          </Link>
        )}
      </div>
    </>
  )
}

/** demo tabLedger. */
function LedgerTab({ place, kind, needle }: { place: Place; kind: string; needle: string }) {
  const { t } = useTranslation()
  const q = useLedger(place.id, kind, useDebounced(needle))
  if (!q.data) return q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />
  return (
    <>
      <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-5 py-3 text-xs dark:border-slate-800">
        <Badge tone="emerald" icon={CircleCheck}>{t('stock.ledgerKept')}</Badge><span className="text-slate-500">{t('stock.ledgerHelp')}</span>
      </div>
      <div className="relative overflow-x-auto thin-scroll">
        <table className="w-full min-w-[960px] text-left text-sm">
          <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
            <tr className="border-b border-slate-100 dark:border-slate-800">
              <th className="px-5 py-3 font-semibold">{t('stock.col.when')}</th><th className={thc}>{t('stock.col.movement')}</th><th className={thc}>{t('stock.col.itemBatch')}</th>
              <th className={`${thc} text-right`}>{t('stock.col.qty')}</th><th className={`${thc} text-right`}>{t('stock.col.balance')}</th><th className={thc}>{t('stock.col.reference')}</th><th className={thc}>{t('stock.col.by')}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
            {q.data.moves.map((m) => (
              <tr key={m.id}>
                <td className={td0}><span className="whitespace-nowrap text-xs">{fmtDateTime(m.at)}</span></td>
                <td className={td}><Badge tone={MOVE_TONE[m.kind]}>{t(`stock.move.${m.kind}`)}</Badge></td>
                <td className={td}><span className="font-medium">{m.item}</span><span className="block font-mono text-xs text-slate-500">{m.batch || '—'}</span></td>
                <td className={`${td} text-right`}><span className={`font-semibold tabular-nums ${m.qty > 0 ? 'text-emerald-600' : 'text-rose-600'}`}>{m.qty > 0 ? '+' : '−'}{Math.abs(m.qty)}</span></td>
                <td className={`${td} text-right tabular-nums text-slate-500`}>{m.balance}</td>
                <td className={td}><span className="font-mono text-xs">{m.refNo}</span>{m.note && <span className="block max-w-[220px] truncate text-xs text-slate-500">{m.note}</span>}</td>
                <td className={`${td} text-xs`}>{m.by}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {q.data.moves.length === 0 && <div className="px-5 py-12 text-center text-sm text-slate-500">{t('stock.noMoves')}</div>}
      </div>
    </>
  )
}

/** demo tabCount: type what is on the shelf; posting writes one count row per difference. */
function CountTab({ place, stock, needle, open }: { place: Place; stock: Stock; needle: string; open: (d: Dialog) => void }) {
  const { t } = useTranslation()
  const [counts, setCounts] = useState<Record<string, string>>({})
  const q = useDebounced(needle).trim().toLowerCase()
  const itemOf = (b: BatchStock) => stock.items.find((x) => x.id === b.itemId)
  const list = stock.batches.filter((b) => { const x = itemOf(b); return x && matches(x, q) }).sort((a, b) => (itemOf(a)?.name ?? '').localeCompare(itemOf(b)?.name ?? '') || (a.expiry ?? '').localeCompare(b.expiry ?? ''))
  const filled = Object.entries(counts).filter(([, v]) => v !== '' && Number.isInteger(Number(v)) && Number(v) >= 0)
  const canCount = place.can.includes('stock:adjust')
  const post = () => {
    if (!filled.length) return toast(t('stock.nothingCounted'), t('stock.nothingCountedText'), 'amber', ClipboardCheck)
    open({ kind: 'count', lines: filled.flatMap(([id, v]) => { const b = stock.batches.find((x) => x.id === id); return b ? [{ batch: b, counted: Number(v) }] : [] }) })
  }
  return (
    <>
      <div className="flex flex-wrap items-center gap-3 border-b border-slate-100 px-5 py-3 dark:border-slate-800">
        <p className="flex-1 text-xs text-slate-500">{t('stock.countHelp')}</p>
        <span className="text-xs font-semibold text-slate-500">{t('stock.nCounted', { n: filled.length })}</span>
        {canCount && <Button kind="primary" size="h-9 px-3" icon={ClipboardCheck} onClick={post}>{t('stock.postCount')}</Button>}
      </div>
      <div className="relative overflow-x-auto thin-scroll">
        <table className="w-full min-w-[720px] text-left text-sm">
          <thead className="text-[11px] uppercase tracking-wider text-slate-500 dark:text-slate-400">
            <tr className="border-b border-slate-100 dark:border-slate-800">
              <th className="px-5 py-3 font-semibold">{t('stock.col.item')}</th><th className={thc}>{t('stock.col.batchExpiry')}</th><th className={`${thc} text-right`}>{t('stock.col.system')}</th>
              <th className={thc}>{t('stock.col.counted')}</th><th className={thc}>{t('stock.col.difference')}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
            {list.map((b) => {
              const x = itemOf(b), v = counts[b.id] ?? ''
              return (
                <tr key={b.id}>
                  <td className={td0}><span className="font-medium">{x?.name}</span><span className="block text-xs text-slate-500">{x?.form}</span></td>
                  <td className={td}><span className="font-mono text-xs">{b.no || '—'}</span> <span className="text-xs text-slate-500">{mmyy(b.expiry)}</span> <ExpTag b={b} today={stock.today} /></td>
                  <td className={`${td} text-right tabular-nums`}>{b.qty}</td>
                  <td className={td}><input type="number" min={0} className="field !h-8 !w-24 tabular-nums" value={v} disabled={!canCount}
                    onChange={(e) => setCounts((c) => ({ ...c, [b.id]: e.target.value }))} aria-label={t('stock.countedOf', { name: x?.name, batch: b.no })} /></td>
                  <td className={`${td} tabular-nums`}><Diff v={v} sys={b.qty} /></td>
                </tr>
              )
            })}
          </tbody>
        </table>
        {list.length === 0 && <div className="px-5 py-12 text-center text-sm text-slate-500">{t('stock.noBatches')}</div>}
      </div>
    </>
  )
}

/** demo diffTag. */
function Diff({ v, sys }: { v: string; sys: number }) {
  const { t } = useTranslation()
  if (v === '') return <span className="text-xs text-slate-400">—</span>
  const n = Number(v)
  if (n === sys) return <Badge tone="emerald">{t('stock.matches')}</Badge>
  return <span className={`font-semibold ${n > sys ? 'text-emerald-600' : 'text-rose-600'}`}>{n > sys ? '+' : '−'}{Math.abs(n - sys)}</span>
}

/** Transfers to and from this place; the destination receives what arrived. No demo screen: built from the kit. */
function TransfersTab({ place, q, open }: { place: Place; q: ReturnType<typeof useTransfers>; open: (d: Dialog) => void }) {
  const { t } = useTranslation()
  const places = usePlaces().data?.places ?? []
  const nameOf = (id: string) => places.find((p) => p.id === id)?.name ?? ''
  if (!q.data) return q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />
  const list = q.data.transfers
  if (!list.length) return <Empty icon={ArrowLeftRight} tone="violet" title={t('stock.noTransfers')} text={t('stock.noTransfersText')} />
  return (
    <ul className="divide-y divide-slate-100 dark:divide-slate-800">
      {list.map((x) => {
        const into = x.toId === place.id, short = x.lines.reduce((a, l) => a + (l.received === null ? 0 : l.sent - l.received), 0)
        return (
          <li key={x.id} className="flex flex-wrap items-center gap-3 px-5 py-3">
            <span className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-violet-50 text-violet-600 dark:bg-violet-500/10 dark:text-violet-300">{into ? <PackageCheck className="h-4 w-4" /> : <Truck className="h-4 w-4" />}</span>
            <div className="min-w-0 flex-1">
              <p className="text-sm font-medium"><span className="font-mono text-xs">{x.number}</span> · {into ? t('stock.fromPlace', { name: nameOf(x.fromId) }) : t('stock.toPlace', { name: nameOf(x.toId) })}</p>
              <p className="truncate text-xs text-slate-500">{x.lines.map((l) => `${l.item} ${l.batchNo} × ${l.sent}`).join(', ')}</p>
              <p className="text-xs text-slate-500">{t('stock.sentBy', { name: x.sentBy, at: fmtDateTime(x.sentAt) })}{x.receivedAt && <> · {t('stock.receivedBy', { name: x.receivedBy, at: fmtDateTime(x.receivedAt) })}</>}</p>
              {short > 0 && <p className="text-xs font-semibold text-rose-600">{t('stock.shortBy', { n: short })}{x.note && <> — {x.note}</>}</p>}
            </div>
            {x.status === 'sent'
              ? (into && place.can.includes('stock:receive') ? <Button kind="primary" size="h-8 px-3" icon={PackageCheck} onClick={() => open({ kind: 'take', transfer: x })}>{t('stock.receiveTransfer')}</Button> : <Badge tone="amber">{t('stock.inTransit')}</Badge>)
              : <Badge tone={short ? 'rose' : 'emerald'}>{t(short ? 'stock.receivedShort' : 'stock.received')}</Badge>}
          </li>
        )
      })}
    </ul>
  )
}

/** Adjustments, write-offs and counts: pending ones wait for someone else above the limit. No demo screen: built from the kit. */
function ApprovalsTab({ q, open }: { q: ReturnType<typeof useAdjustments>; open: (d: Dialog) => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const running = useRef(false)
  if (!q.data) return q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />
  const list = q.data.adjustments
  if (!list.length) return <Empty icon={SlidersHorizontal} tone="amber" title={t('stock.noAdjustments')} text={t('stock.noAdjustmentsText')} />
  const approve = async (a: Adjustment) => {
    if (running.current) return
    running.current = true
    try {
      await hospital.post(`/stock/adjustments/${a.id}/approve`, {})
      toast(t('stock.approved'), a.number, 'emerald', CircleCheck)
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('common.serverError'), '', 'rose', CircleX)
    } finally {
      running.current = false
      refreshStock(qc)
    }
  }
  const tone = { pending: 'amber', posted: 'emerald', rejected: 'slate' } as const
  return (
    <ul className="divide-y divide-slate-100 dark:divide-slate-800">
      {list.map((a) => (
        <li key={a.id} className="flex flex-wrap items-center gap-3 px-5 py-3">
          <span className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-amber-50 text-amber-600 dark:bg-amber-500/10 dark:text-amber-300">{a.kind === 'count' ? <ClipboardCheck className="h-4 w-4" /> : a.kind === 'write_off' ? <Trash2 className="h-4 w-4" /> : <SlidersHorizontal className="h-4 w-4" />}</span>
          <div className="min-w-0 flex-1">
            <p className="text-sm font-medium"><span className="font-mono text-xs">{a.number}</span> · {t(`stock.adjKind.${a.kind}`)} · {a.reason} <span className={`tabular-nums ${a.valuePaise < 0 ? 'text-rose-600' : 'text-emerald-600'}`}>{a.valuePaise < 0 ? '−' : '+'}{inr(Math.abs(a.valuePaise))}</span></p>
            <p className="truncate text-xs text-slate-500">{a.lines.filter((l) => l.qty !== 0).map((l) => `${l.item} ${l.batchNo} ${l.qty > 0 ? '+' : '−'}${Math.abs(l.qty)}`).join(', ') || t('stock.allMatched')}</p>
            <p className="text-xs text-slate-500">{a.createdBy} · {fmtDateTime(a.createdAt)}{a.decidedBy && <> · {t(a.status === 'rejected' ? 'stock.rejectedBy' : 'stock.approvedBy', { name: a.decidedBy })}</>}{a.rejectReason && <> — {a.rejectReason}</>}{a.note && <> · {a.note}</>}</p>
          </div>
          <Badge tone={tone[a.status]}>{t(`stock.adjStatus.${a.status}`)}</Badge>
          {a.canDecide && <>
            <Button size="h-8 px-3" icon={X} onClick={() => open({ kind: 'decide', adjustment: a })}>{t('stock.reject')}</Button>
            <Button kind="primary" size="h-8 px-3" icon={CircleCheck} onClick={() => void approve(a)}>{t('stock.approve')}</Button>
          </>}
          {a.status === 'pending' && a.mine && <span className="flex items-center gap-1 text-xs text-amber-600"><TriangleAlert className="h-3.5 w-3.5" />{t('stock.waitsForOther')}</span>}
        </li>
      ))}
    </ul>
  )
}
