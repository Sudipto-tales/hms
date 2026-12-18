import { Download, FileDown, FileSpreadsheet, Info, IndianRupee, Package, Receipt, TrendingUp, Users, Wallet, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { saveFile } from '../../../lib/download.ts'
import { inr } from '../../../lib/money.ts'
import { Bars } from '../../../ui/Bars.tsx'
import { Button } from '../../../ui/Button.tsx'
import { Bar, CardHead, Note, Table, Tile } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, type Tone } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { hospital } from '../api.ts'
import { shortRupees } from '../home/home.ts'
import { useAct } from '../hr/hr.ts'
import { can, useHospital, useMe } from '../session.ts'
import { PERIODS, change, longDay, monthOf, monthYear, shortDay, topOf, useReport, type Part, type Period, type Report } from './reports.ts'

/** demo renderAnalytics */
export default function AnalyticsPage() {
  const { t } = useTranslation()
  const me = useMe()
  const { name } = useHospital()
  const [period, setPeriod] = useState<Period>('month')
  const q = useReport(period, can(me, 'report:finance'))
  const { busy, act } = useAct()
  const crumbs: [string, string?][] = [[name, '/'], [t('hshell.analytics')]]
  if (!can(me, 'report:finance')) return <Page title={t('hshell.analytics')} crumbs={crumbs}><div className={CARD}><NoAccess /></div></Page>
  const download = (format: 'csv' | 'pdf') => act(async () => {
    saveFile(await hospital.file(`/analytics/export?period=${period}&format=${format}`), `analytics-${q.data!.from}-to-${q.data!.to}.${format}`)
    toast(t('reports.ready'), undefined, 'teal', Download)
  }, t('reports.failed'))
  return (
    <Page title={t('hshell.analytics')} sub={t('reports.sub')} crumbs={crumbs} actions={<>
      <Button icon={FileSpreadsheet} aria-label={t('reports.csvLabel')} disabled={busy || !q.data} onClick={() => void download('csv')}>{t('reports.csv')}</Button>
      <Button icon={FileDown} aria-label={t('reports.pdfLabel')} disabled={busy || !q.data} onClick={() => void download('pdf')}>{t('reports.pdf')}</Button></>}>
      <div className="space-y-5">
        <div className="thin-scroll overflow-x-auto"><Segmented label={t('reports.period')} value={period} onChange={setPeriod} options={PERIODS.map((p) => [p, t(`reports.periods.${p}`)])} /></div>
        {q.data ? <Figures r={q.data} /> : <div className={CARD}>{q.isError ? <Failed onRetry={() => void q.refetch()} /> : <Loading />}</div>}
      </div>
    </Page>
  )
}

function Figures({ r }: { r: Report }) {
  const { t } = useTranslation()
  const go = useNavigate()
  const { now, before } = r
  const compare = (a: number, b: number) => {
    const pct = change(a, b)
    if (pct === null) return undefined
    const words = pct === 0 ? t('reports.same') : t(pct > 0 ? 'reports.up' : 'reports.down', { pct: Math.abs(pct) })
    return <span title={words}><span aria-hidden="true">{pct > 0 ? '+' : ''}{pct}%</span><span className="sr-only">{words}</span></span>
  }
  const tiles: [LucideIcon, Tone, string, string, [number, number]?, string?][] = [
    [IndianRupee, 'emerald', t('reports.revenue'), inr(now.revenuePaise), [now.revenuePaise, before.revenuePaise]],
    [Wallet, 'teal', t('reports.collected'), inr(now.takenPaise), [now.takenPaise, before.takenPaise]],
    [Users, 'sky', t('reports.visits'), now.visits.toLocaleString('en-IN'), [now.visits, before.visits]],
    [TrendingUp, 'violet', t('reports.average'), inr(now.averagePaise), [now.averagePaise, before.averagePaise]],
    [Receipt, 'amber', t('reports.dues'), inr(r.duePaise), undefined, '/billing'],
  ]
  if (r.stock) tiles.push([Package, 'slate', t('reports.stock'), inr(r.stock.paise), undefined, '/stock'])
  const label = { day: shortDay, week: shortDay, month: monthOf }[r.step]
  const full = (b: Report['series'][number]) => (r.step === 'month' ? monthYear(b.from) : b.from === b.to ? longDay(b.from) : t('reports.range', { from: shortDay(b.from), to: longDay(b.to) }))
  return (
    <div className="fade-in space-y-5">
      <p className="text-sm text-slate-500 dark:text-slate-400">{t('reports.range', { from: longDay(r.from), to: longDay(r.to) })} · {t('reports.against', { from: longDay(r.beforeFrom), to: longDay(r.beforeTo) })}</p>
      <div className={`grid gap-4 sm:grid-cols-2 ${tiles.length > 5 ? 'lg:grid-cols-3' : 'lg:grid-cols-5'}`}>
        {tiles.map(([icon, tone, name, value, pair, to]) => <Tile key={name} icon={icon} tone={tone} label={name} value={value} sub={pair && compare(...pair)} onClick={to ? () => void go(to) : undefined} />)}
      </div>
      {now.reversedPaise > 0 && <Note icon={Info}>{t('reports.reversed', { amount: inr(now.reversedPaise) })}</Note>}
      <div className="grid gap-5 lg:grid-cols-3">
        <section className={`${CARD} lg:col-span-2`} aria-label={t('reports.trend')}>
          <CardHead title={t('reports.trend')} sub={t(`reports.per.${r.step}`)} />
          <Bars label={t('reports.trend')} by={t(`reports.by.${r.step}`)} show={inr} axis={shortRupees} series={[{ name: t('reports.revenue'), color: 'sky' }, { name: t('reports.collected'), color: 'amber' }]}
            groups={r.series.map((b) => ({ label: label(b.from), full: full(b), values: [b.revenuePaise, b.takenPaise] }))} />
        </section>
        <Shares title={t('reports.modes')} list={r.modes} nameOf={(p) => t(`cpay.methods.${p.name as 'upi'}`)} />
      </div>
      <div className="grid gap-5 lg:grid-cols-2">
        <Shares title={t('reports.departments')} list={r.departments} />
        <Shares title={t('reports.services')} list={r.services} counted />
      </div>
      <section className={CARD} aria-label={t('reports.doctors')}>
        <CardHead title={t('reports.doctors')} />
        <Table rows={r.doctors} rowKey={(d) => d.id} minWidth="480px" empty={<p className="px-5 py-8 text-center text-sm text-slate-500">{t('reports.noDoctors')}</p>} columns={[
          { head: t('reports.doctor'), cell: (d) => <><p className="font-medium">{d.name}</p><p className="text-xs text-slate-500">{d.specialty}</p></> },
          { head: t('reports.seen'), right: true, className: 'tabular-nums', cell: (d) => d.seen.toLocaleString('en-IN') },
          { head: t('reports.billed'), right: true, className: 'tabular-nums', cell: (d) => inr(d.paise) }]} />
      </section>
    </div>
  )
}

/** Each row's share of the whole: one colour, the amount and per cent in words. */
function Shares({ title, list, nameOf, counted }: { title: string; list: Part[]; nameOf?: (p: Part) => string; counted?: boolean }) {
  const { t } = useTranslation()
  const whole = list.reduce((s, p) => s + Math.max(0, p.paise), 0)
  const { shown, rest } = topOf(list, 8)
  const named = (p: Part) => (nameOf ? nameOf(p) : p.name.startsWith('@') ? t(`reports.groups.${p.name.slice(1) as 'lab'}`) : p.name)
  const row = (key: string, name: string, p: Part) => {
    const pct = whole > 0 ? Math.round(Math.max(0, p.paise) / whole * 100) : 0
    return (
      <li key={key}>
        <div className="mb-1 flex justify-between gap-3 text-sm"><span className="min-w-0 truncate">{name}{counted && <span className="text-xs text-slate-500"> · {t('reports.times', { n: p.count.toLocaleString('en-IN') })}</span>}</span>
          <span className="shrink-0 tabular-nums text-slate-600 dark:text-slate-300">{inr(p.paise)} · {pct}%</span></div>
        <Bar pct={pct} label={t('reports.share', { name, pct })} />
      </li>
    )
  }
  return (
    <section className={CARD} aria-label={title}>
      <CardHead title={title} />
      {list.length === 0 ? <p className="px-5 py-8 text-center text-sm text-slate-500">{t('reports.none')}</p>
        : <ul className="space-y-4 p-5">{shown.map((p) => row(p.name, named(p), p))}{rest && row('rest', t('reports.others'), rest)}</ul>}
    </section>
  )
}
