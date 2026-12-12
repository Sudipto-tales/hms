import { Bell, CalendarX, CircleCheck, Gem, Hourglass, IndianRupee, Send, Sparkles } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { IconButton } from '../../../ui/Button.tsx'
import { Note, Table, Tile } from '../../../ui/display.tsx'
import { Segmented, Switch } from '../../../ui/form.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'
import { Logo } from '../tenants/parts.tsx'
import { isOn, useSubscriptions, type Row, useDaysLabel } from './billing.ts'
import { SubBadge } from './parts.tsx'
import { SwitchDialog } from './SwitchDialog.tsx'

const FILTERS = ['all', 'soon', 'active', 'trial', 'grace', 'expired'] as const
type Filter = (typeof FILTERS)[number]

const matches = (f: Filter, r: Row) => f === 'all'
  || (f === 'soon' && ['trial', 'active', 'due'].includes(r.status) && r.daysLeft >= 0 && r.daysLeft <= 15)
  || (f === 'active' && (r.status === 'active' || r.status === 'due'))
  || (f === 'expired' && !isOn(r.status))
  || r.status === f

/** What the hospital pays a month, before GST. */
const monthly = (r: Row) => (r.plan?.pricePaise == null ? 0 : r.plan.cycle === 'yearly' ? r.plan.pricePaise / 12 : r.plan.pricePaise)

export default function SubscriptionsPage() {
  const { t } = useTranslation()
  const view = useCan('console:view')
  return (
    <Page title={t('subs.title')} sub={t('subs.sub')} crumbs={[[t('shell.platform'), '/'], [t('subs.title')]]}>
      {view ? <Subscriptions /> : <div className={CARD}><NoAccess /></div>}
    </Page>
  )
}

function Subscriptions() {
  const { t } = useTranslation()
  const days = useDaysLabel()
  const manage = useCan('subscription:manage')
  const extend = useCan('subscription:extend')
  const remind = useSubmit()
  const { data, isError, refetch } = useSubscriptions()
  const [filter, setFilter] = useState<Filter>(() => {
    const asked = new URLSearchParams(window.location.search).get('status')
    return FILTERS.find((f) => f === asked) ?? 'all'
  })
  const [open, setOpen] = useState<Row | null>(null)

  if (!data) return <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
  const n = (...s: Row['status'][]) => data.filter((r) => s.includes(r.status)).length
  const mrr = data.filter((r) => ['active', 'due', 'grace'].includes(r.status)).reduce((a, r) => a + monthly(r), 0)
  const shown = data.filter((r) => matches(filter, r))
  const due = (r: Row) => {
    if (r.invoice && (r.invoice.status === 'issued' || r.invoice.status === 'partially_paid')) return inr(r.invoice.totalPaise - r.invoice.paidPaise)
    return r.plan && r.plan.pricePaise == null ? t('subs.custom') : '—'
  }
  const sendReminder = (r: Row) => void remind.run(async () => {
    await platform.post(`/tenants/${r.tenantId}/subscription/remind`)
    toast(t('subs.reminded'), r.name, 'teal', Send)
  }, (e) => { toast(e.message, r.name, 'rose', Bell); return true })

  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
        <Tile icon={CircleCheck} tone="emerald" label={t('subs.tiles.active')} value={n('active', 'due')} />
        <Tile icon={Sparkles} tone="sky" label={t('subs.tiles.trial')} value={n('trial')} />
        <Tile icon={Hourglass} tone="amber" label={t('subs.tiles.grace')} value={n('grace')} />
        <Tile icon={CalendarX} tone="rose" label={t('subs.tiles.expired')} value={n('expired', 'archived')} />
        <Tile icon={IndianRupee} tone="teal" label={t('subs.tiles.mrr')} value={inr(Math.round(mrr))} />
      </div>
      <section className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <Segmented label={t('subs.filter')} value={filter} onChange={setFilter} options={FILTERS.map((f) => [f, t(`subs.filters.${f}`)])} />
        </div>
        {!data.length ? <Empty icon={Gem} tone="teal" title={t('subs.none')} text={t('subs.noneText')} /> : (
          <Table
            minWidth="1000px" rows={shown} rowKey={(r) => r.tenantId} rowClass={() => 'hover:bg-slate-50 dark:hover:bg-slate-800/40'} empty={t('subs.noneHere')}
            columns={[
              { head: t('subs.col.tenant'), cell: (r) => <Link to={`/tenants/${r.tenantId}/billing`} className="flex items-center gap-3 text-left"><Logo tenant={{ name: r.name }} size="h-9 w-9 text-xs" /><span><span className="block font-medium text-slate-900 dark:text-white">{r.name}</span><span className="block text-xs text-slate-500">{t('tenants.categories.hospital')}</span></span></Link> },
              { head: t('subs.col.plan'), cell: (r) => r.plan?.name ?? '—' },
              { head: t('subs.col.cycle'), cell: (r) => r.plan && <span className="capitalize">{t(`subs.cycle.${r.plan.cycle}`)}</span> },
              { head: t('subs.col.due'), right: true, cell: (r) => <span className="font-semibold tabular-nums">{due(r)}</span> },
              { head: t('subs.col.renews'), cell: (r) => <>{fmtDate(r.renewsAt)}<span className={`block text-[11px] ${r.daysLeft < 0 ? 'text-rose-500' : 'text-slate-400'}`}>{days(r)}</span></> },
              { head: t('subs.col.status'), cell: (r) => <SubBadge status={r.status} /> },
              { head: t('subs.col.active'), cell: (r) => <Switch on={isOn(r.status)} disabled={r.status === 'archived' || !(isOn(r.status) ? manage : extend)} label={t('subs.switchLabel', { name: r.name })} onChange={() => setOpen(r)} /> },
              { head: t('subs.col.actions'), className: 'pr-4', cell: (r) => <div className="flex justify-end gap-1">{manage && <IconButton icon={Send} label={t('subs.remind')} disabled={remind.busy} onClick={() => sendReminder(r)} />}</div> },
            ]}
          />
        )}
      </section>
      <Note tone="sky" icon={Bell}>{t('subs.rule')}</Note>
      {open && <SwitchDialog tenant={{ id: open.tenantId, name: open.name }} off={isOn(open.status)} cycle={open.plan?.cycle ?? 'yearly'} onClose={() => setOpen(null)} />}
    </div>
  )
}
