import { useQuery } from '@tanstack/react-query'
import { BedDouble, BedSingle, Boxes, FlaskRound, Pill, ReceiptText, ScanLine, ShieldCheck, ShoppingCart, Siren, TriangleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { inr, today } from '../../../lib/money.ts'
import { Badge, Bar } from '../../../ui/display.tsx'
import { occupancy, useBoard } from '../beds/beds.ts'
import { EST, TRI, useER } from '../emergency/er.ts'
import { sortWork, TONE as LAB_TONE, useWorklist as useLab, type Item, type Status as LabStatus } from '../lab/lab.ts'
import { Criticals as LabCards } from '../lab/LabPage.tsx'
import { usePharmacyCounters, useQueue, useSales } from '../pharmacy/pharmacy.ts'
import { sortStudies, TONE as RAD_TONE, useWorklist as useRad, type Status as RadStatus } from '../radiology/rad.ts'
import { Criticals as RadCards } from '../radiology/RadiologyPage.tsx'
import { hospital } from '../api.ts'
import { branchId } from '../branch.ts'
import { useMe } from '../session.ts'
import { usePlaces, usePOs, type Stock } from '../stock/stock.ts'
import { Box, More, None, Num, Row, Rows } from './parts.tsx'

// ---- beds and emergency ----

export function Beds() {
  const { t } = useTranslation()
  const q = useBoard()
  const all = (q.data?.wards ?? []).filter((w) => w.active).map(occupancy), occ = all.reduce((n, w) => n + w.occ, 0), total = all.reduce((n, w) => n + w.total, 0)
  return <Num q={q} icon={BedDouble} tone="sky" label={t('home.beds')} value={() => <>{occ}<span className="text-sm font-medium text-slate-400"> / {total}</span></>} sub={() => (total ? `${Math.round(occ / total * 100)}%` : '')} to="/beds" />
}
export function BedsFree() {
  const { t } = useTranslation()
  const q = useBoard()
  return <Num q={q} icon={BedSingle} tone="emerald" label={t('home.bedsFree')} value={() => q.data!.wards.filter((w) => w.active).flatMap((w) => w.beds).filter((b) => b.active && b.status === 'available').length} to="/beds" />
}
export function Wards() {
  const { t } = useTranslation()
  const q = useBoard()
  const wards = (q.data?.wards ?? []).filter((w) => w.active)
  return (
    <Box q={q} title={t('home.wards')} sub={() => t('home.wardsSub')} right={<More to="/beds">{t('home.bedBoard')}</More>}>
      {() => wards.length === 0 ? <None>{t('common.nothing')}</None> : <div className="space-y-3.5 p-5">{wards.map((w) => {
        const o = occupancy(w)
        return <div key={w.id}><p className="mb-1 flex justify-between text-sm"><span>{w.name}</span><span className="tabular-nums text-slate-500">{o.occ}/{o.total}</span></p><Bar pct={o.pct} tone={o.pct >= 90 ? 'rose' : 'sky'} label={w.name} /></div>
      })}</div>}
    </Box>
  )
}
export function ERNow() {
  const { t } = useTranslation()
  const q = useER()
  return <Num q={q} icon={Siren} tone="rose" label={t('home.er')} value={() => q.data!.active.length} to="/emergency" />
}
export function ERList() {
  const { t } = useTranslation()
  const q = useER()
  const list = [...(q.data?.active ?? [])].sort((a, b) => a.triage - b.triage || a.arrivedAt.localeCompare(b.arrivedAt))
  return (
    <Box q={q} title={t('home.erList')} sub={() => t('home.erSub')} right={<More to="/emergency">{t('hshell.emergency')}</More>}>
      {() => list.length === 0 ? <None>{t('home.erNone')}</None> : <Rows>{list.slice(0, 8).map((v) => (
        <Row key={v.id} badge={String(v.triage)} tone={TRI[v.triage]!.tone} title={v.patient.name} sub={[v.complaint, v.bay, v.doctor].filter(Boolean).join(' · ')}><Badge tone={EST[v.status]}>{t(`er.status.${v.status}`)}</Badge></Row>))}</Rows>}
    </Box>
  )
}

// ---- lab and imaging ----

const labDone = (x: Item) => x.status === 'released' || x.status === 'cancelled'
function LabNum({ of, icon, tone, label }: { of: LabStatus[]; icon: typeof FlaskRound; tone: 'amber' | 'violet' | 'teal'; label: string }) {
  const q = useLab()
  return <Num q={q} icon={icon} tone={tone} label={label} value={() => q.data!.items.filter((x) => of.includes(x.status)).length} to="/lab" />
}
export function LabToCollect() { const { t } = useTranslation(); return <LabNum of={['ordered']} icon={FlaskRound} tone="amber" label={t('home.toCollect')} /> }
export function LabInProcess() { const { t } = useTranslation(); return <LabNum of={['collected', 'processing']} icon={FlaskRound} tone="violet" label={t('home.inProcess')} /> }
export function LabToVerify() { const { t } = useTranslation(); return <LabNum of={['review']} icon={ShieldCheck} tone="teal" label={t('home.toVerify')} /> }
export function LabList() {
  const { t } = useTranslation()
  const q = useLab()
  const list = sortWork((q.data?.items ?? []).filter((x) => !labDone(x)))
  return (
    <Box q={q} title={t('home.labWork')} sub={() => t('home.open_n', { n: list.length })} right={<More to="/lab">{t('hshell.lab')}</More>}>
      {() => list.length === 0 ? <None>{t('home.allDone')}</None> : <Rows>{list.slice(0, 8).map((x) => (
        <Row key={x.id} icon={FlaskRound} tone={x.critical || x.priority === 'urgent' ? 'rose' : 'sky'} title={`${x.patient.name} · ${x.name}`} sub={`${x.number} · ${x.section}`}>
          {x.priority === 'urgent' && <Badge tone="rose">{t('lab.urgent')}</Badge>}<Badge tone={LAB_TONE[x.status]}>{t(`lab.status.${x.status}`)}</Badge></Row>))}</Rows>}
    </Box>
  )
}
export function LabCritical() { const go = useNavigate(); return <LabCards onOpen={() => void go('/lab')} /> }

function RadNum({ of, tone, label }: { of: RadStatus[]; tone: 'amber' | 'violet'; label: string }) {
  const q = useRad()
  return <Num q={q} icon={ScanLine} tone={tone} label={label} value={() => q.data!.orders.filter((x) => of.includes(x.status)).length} to="/radiology" />
}
export function RadToScan() { const { t } = useTranslation(); return <RadNum of={['scheduled', 'scanning']} tone="amber" label={t('home.toScan')} /> }
export function RadToReport() { const { t } = useTranslation(); return <RadNum of={['awaiting_report']} tone="violet" label={t('home.toReport')} /> }
export function RadList() {
  const { t } = useTranslation()
  const q = useRad()
  const list = sortStudies((q.data?.orders ?? []).filter((x) => x.status !== 'reported' && x.status !== 'cancelled'))
  return (
    <Box q={q} title={t('home.radWork')} sub={() => t('home.open_n', { n: list.length })} right={<More to="/radiology">{t('hshell.radiology')}</More>}>
      {() => list.length === 0 ? <None>{t('home.allDone')}</None> : <Rows>{list.slice(0, 8).map((x) => (
        <Row key={x.id} icon={ScanLine} tone={x.priority === 'urgent' ? 'rose' : 'violet'} title={`${x.patient.name} · ${x.study}`} sub={x.number}>
          {x.priority === 'urgent' && <Badge tone="rose">{t('lab.urgent')}</Badge>}<Badge tone={RAD_TONE[x.status]}>{t(`rad.status.${x.status}`)}</Badge></Row>))}</Rows>}
    </Box>
  )
}
export function RadCritical() { const go = useNavigate(); return <RadCards onOpen={() => void go('/radiology')} /> }

// ---- pharmacy and stock ----

/** The person's own counter, or the first one of the branch. */
function useCounter() {
  const q = usePharmacyCounters()
  const all = q.data?.pharmacies ?? []
  return { q, id: (all.find((p) => p.own) ?? all[0])?.id ?? '' }
}
// Without a counter the second question is never asked: that is zero, not loading for ever.
const through = <Q extends { data: unknown; isError: boolean; refetch: () => unknown }>(c: ReturnType<typeof useCounter>, q: Q) => ({
  data: c.q.data && !c.id ? true : q.data, isError: c.q.isError || q.isError, refetch: c.q.isError ? c.q.refetch : q.refetch,
}) as Parameters<typeof Num>[0]['q']

export function RxWaiting() {
  const { t } = useTranslation()
  const c = useCounter(), q = useQueue(c.id)
  return <Num q={through(c, q)} icon={Pill} tone="amber" label={t('home.rxWaiting')} value={() => q.data?.queue.length ?? 0} to="/pharmacy/queue" />
}
export function SoldToday() {
  const { t } = useTranslation()
  const c = useCounter(), q = useSales(c.id, today(), '')
  return <Num q={through(c, q)} icon={ReceiptText} tone="emerald" label={t('home.sold')} value={() => inr((q.data?.sales ?? []).reduce((n, s) => n + s.totalPaise - s.returnedPaise, 0))} sub={() => t('home.slips', { count: q.data?.sales.length ?? 0 })} to="/pharmacy/sales" />
}
export function RxList() {
  const { t } = useTranslation()
  const c = useCounter(), q = useQueue(c.id)
  const list = q.data?.queue ?? []
  return (
    <Box q={through(c, q)} title={t('home.rxList')} sub={() => t('home.open_n', { n: list.length })} right={<More to="/pharmacy/queue">{t('hshell.rxQueue')}</More>}>
      {() => list.length === 0 ? <None>{t('home.allDone')}</None> : <Rows>{list.slice(0, 8).map((r) => <Row key={r.id} icon={Pill} tone="amber" title={r.patient.name} sub={`${r.number} · ${r.doctor}`} />)}</Rows>}
    </Box>
  )
}

/** Every active stock place this person sees at this branch, read together. */
function useLow() {
  const at = branchId()
  const places = usePlaces()
  const ids = (places.data?.places ?? []).filter((p) => p.active && (!at || p.branchId === at)).map((p) => p.id)
  const q = useQuery({
    queryKey: ['stock', 'low', ids], enabled: !!places.data,
    queryFn: async () => (await Promise.all(ids.map(async (id) => ({ id, stock: await hospital.get<Stock>(`/stock?place=${id}`) })))).flatMap(({ id, stock }) => {
      const place = places.data!.places.find((p) => p.id === id)!.name
      return stock.items.filter((i) => (i.reorder > 0 && i.qty <= i.reorder) || i.expired > 0).map((i) => ({ ...i, place, key: id + i.id, low: i.reorder > 0 && i.qty <= i.reorder }))
    }),
  })
  return { ...q, isError: places.isError || q.isError, refetch: places.isError ? places.refetch : q.refetch } as typeof q
}
export function LowStock() {
  const { t } = useTranslation()
  const q = useLow()
  return <Num q={q} icon={Boxes} tone="amber" label={t('home.low')} value={() => q.data!.filter((i) => i.low).length} to="/stock" />
}
export function Expired() {
  const { t } = useTranslation()
  const q = useLow()
  return <Num q={q} icon={TriangleAlert} tone="rose" label={t('home.expired')} value={() => q.data!.filter((i) => i.expired > 0).length} to="/stock" />
}
export function StockList() {
  const { t } = useTranslation()
  const q = useLow()
  return (
    <Box q={q} title={t('home.stockList')} sub={() => t('home.stockSub')} right={<More to="/stock">{t('hshell.stock')}</More>}>
      {() => q.data!.length === 0 ? <None>{t('home.stockFine')}</None> : <Rows>{q.data!.slice(0, 8).map((i) => (
        <Row key={i.key} icon={Boxes} tone={i.expired > 0 ? 'rose' : 'amber'} title={i.name} sub={i.place}>
          {i.expired > 0 && <Badge tone="rose">{t('home.expiredN', { n: i.expired })}</Badge>}{i.low && <Badge tone="amber">{t('home.leftN', { n: i.qty, unit: i.baseUnit })}</Badge>}</Row>))}</Rows>}
    </Box>
  )
}
export function POsOpen() {
  const { t } = useTranslation()
  const me = useMe()
  const q = usePOs()
  return <Num q={q} icon={ShoppingCart} tone="sky" label={t(me.perms?.includes('purchase:approve') ? 'home.poApprove' : 'home.poOpen')}
    value={() => q.data!.orders.filter((o) => (q.data!.canApprove ? o.status === 'pending' : ['pending', 'approved', 'partial'].includes(o.status))).length} to="/purchase" />
}
