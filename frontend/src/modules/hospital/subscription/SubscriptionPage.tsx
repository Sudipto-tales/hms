import { useQuery } from '@tanstack/react-query'
import { BadgeIndianRupee, Bell, CalendarClock, CalendarX, CircleCheck, CircleX, Download, Gem, GitBranch, Hourglass, KeyRound, Landmark, Receipt, Repeat, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, Bar, CardHead, Note, Table } from '../../../ui/display.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Empty, Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { can, useHospital, useMe, type Subscription } from '../session.ts'
import { PayDialog } from './PayDialog.tsx'
import { ChangeDialog, PlanCards, type Offer, type Target } from './PlanCards.tsx'
import { PendingChange, type PlanChange } from '../../../ui/QuoteBox.tsx'
import { useQueryClient } from '@tanstack/react-query'

type Invoice = { id: string; number: string; issuedAt: string; dueAt: string; periodStart: string; periodEnd: string; taxPaise: number; totalPaise: number; paidPaise: number; status: 'issued' | 'partially_paid' | 'paid' | 'cancelled'; kind: 'renewal' | 'upgrade' }
type Payment = { id: string; number: string; invoiceNumber: string; method: string; utr: string; amountPaise: number; paidOn: string; status: 'pending' | 'approval' | 'verified' | 'partial' | 'rejected'; receivedPaise: number | null; rejectReason?: string; receiptNumber?: string }
type Data = {
  subscription: Subscription | null
  payments: Payment[]
  creditPaise: number
  plan: { planId: string; versionId: string; name: string; cycle: 'monthly' | 'yearly'; pricePaise: number | null; limits: { branches: number | null; users: number | null } } | null
  change: PlanChange | null
  offers: Offer[]
  invoices: Invoice[]
  usage: { logins: number; branches: number }
  gstin: string
  legalName: string
}

const unpaid = (i: Invoice) => i.status === 'issued' || i.status === 'partially_paid'

/** Opens a PDF: the link is asked for on each click, as it lasts an hour. */
async function openPDF(id: string, path = `/subscription/invoices/${id}/pdf`) {
  const tab = window.open('', '_blank')
  try {
    const { url } = await hospital.get<{ url: string }>(path)
    if (tab) { tab.opener = null; tab.location.href = url } else window.location.href = url
  } catch (e) {
    tab?.close()
    throw e
  }
}

export default function SubscriptionPage() {
  const { t } = useTranslation()
  const me = useMe()
  const allowed = can(me, 'subscription:view')
  const { name } = useHospital()
  const { data, isError, refetch } = useQuery({ queryKey: ['subscription'], queryFn: () => hospital.get<Data>('/subscription'), enabled: allowed })
  return (
    <Page title={t('hsub.title')} sub={t('hsub.sub')} crumbs={[[name, '/'], [t('hsub.title')]]}>
      {!allowed ? <div className={CARD}><NoAccess /></div>
        : !data ? <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
          : !data.subscription || !data.plan ? <div className={CARD}><Empty icon={Gem} title={t('hsub.none')} text={t('hsub.noneText')} /></div>
            : <Loaded data={data} sub={data.subscription} plan={data.plan} />}
    </Page>
  )
}

function Loaded({ data, sub: s, plan }: { data: Data; sub: Subscription; plan: NonNullable<Data['plan']> }) {
  const { t } = useTranslation()
  const pdf = useSubmit()
  const open = data.invoices.find(unpaid)
  const yearly = plan.cycle === 'yearly'
  const next = open?.totalPaise ?? (plan.pricePaise == null ? null : Math.round(plan.pricePaise * 1.18))
  const daysLeft = Math.max(0, s.daysLeft)
  const download = (id: string) => void pdf.run(() => openPDF(id))
  const receipt = (id: string) => void pdf.run(() => openPDF(id, `/subscription/payments/${id}/receipt`))
  const [paying, setPaying] = useState<string | true | false>(false)
  const [target, setTarget] = useState<Target | null>(null)
  const queries = useQueryClient()
  const canChange = !data.change && (s.status === 'trial' || s.status === 'active')
  const other = yearly ? 'monthly' : 'yearly'
  const self = data.offers.find((o) => o.planId === plan.planId)
  const cancel = () => void pdf.run(async () => {
    await hospital.del('/subscription/plan-change')
    toast(t('planChange.cancelled'), plan.name, 'teal', Repeat)
    void queries.invalidateQueries({ queryKey: ['subscription'] })
  })

  const meter = (Icon: LucideIcon, label: string, used: number, max: number | null) => {
    const pct = max == null ? 12 : (used / max) * 100
    const tone = pct > 90 ? 'rose' : pct > 75 ? 'amber' : 'teal'
    return (
      <div>
        <div className="mb-1.5 flex items-center gap-2 text-sm"><Icon className="h-4 w-4 text-slate-400" /><span className="flex-1 text-slate-600 dark:text-slate-300">{label}</span>
          <span className="font-semibold tabular-nums text-slate-900 dark:text-white">{used.toLocaleString('en-IN')}</span><span className="text-xs text-slate-400">/ {max == null ? t('hsub.unlimited') : max.toLocaleString('en-IN')}</span></div>
        <Bar pct={pct} tone={tone} label={label} />
      </div>
    )
  }

  return (
    <div className="fade-in space-y-5">
      <RenewPanel sub={s} invoice={open} onPay={() => setPaying(true)} />
      {paying && <PayDialog plan={plan.name} invoiceId={typeof paying === 'string' ? paying : undefined} onClose={() => setPaying(false)} />}
      {target && <ChangeDialog target={target} current={plan} onClose={() => setTarget(null)} onPay={(id) => { setTarget(null); setPaying(id) }} />}
      {data.change && <PendingChange change={data.change} busy={pdf.busy} onCancel={cancel} />}
      {pdf.error && <Note tone="rose" icon={CircleX}>{pdf.error}</Note>}
      <div className="grid gap-5 xl:grid-cols-3">
        <section className="relative overflow-hidden rounded-2xl border border-teal-200 bg-gradient-to-br from-teal-600 to-teal-800 p-6 text-white shadow-card xl:col-span-2 dark:border-teal-500/30">
          <div className="pointer-events-none absolute -right-10 -top-10 h-48 w-48 rounded-full bg-white/10" /><div className="pointer-events-none absolute -bottom-16 right-24 h-40 w-40 rounded-full bg-white/5" />
          <div className="relative flex flex-wrap items-start gap-4">
            <span className="grid h-12 w-12 place-items-center rounded-xl bg-white/15"><Gem className="h-6 w-6" /></span>
            <div className="min-w-0 flex-1"><p className="text-xs font-semibold uppercase tracking-wider text-teal-100">{t('hsub.current')}</p>
              <p className="text-2xl font-bold">{plan.name}</p>
              <p className="mt-0.5 text-sm text-teal-100">{plan.pricePaise == null ? t('hsub.customPrice') : t(yearly ? 'hsub.perYear' : 'hsub.perMonth', { price: inr(plan.pricePaise) })}</p></div>
            <span className="inline-flex items-center gap-1.5 rounded-full bg-white/15 px-3 py-1 text-xs font-semibold"><CircleCheck className="h-3.5 w-3.5" />{t(`hsub.status.${s.status}`)}</span>
          </div>
          <div className="relative mt-6 grid gap-4 sm:grid-cols-3">
            {([
              [CalendarClock, t('hsub.renewsOn'), fmtDate(s.renewsAt), t('hsub.daysLeft', { count: daysLeft })],
              [Landmark, t('hsub.payBy'), t('hsub.payByValue'), t('hsub.payByText')],
              [Receipt, t(open ? 'hsub.due' : 'hsub.next'), next == null ? '—' : inr(next), t('hsub.inclGst')],
            ] as const).map(([Icon, l, v, x]) => (
              <div key={l} className="rounded-xl bg-white/10 p-3"><p className="flex items-center gap-1.5 text-xs text-teal-100"><Icon className="h-3.5 w-3.5" />{l}</p><p className="mt-1 font-semibold">{v}</p><p className="text-[11px] text-teal-100/80">{x}</p></div>
            ))}
          </div>
          <div className="relative mt-5 flex flex-wrap items-center gap-2">
            {open && <button type="button" onClick={() => setPaying(open?.id ?? true)} className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-white px-3.5 text-sm font-semibold text-teal-800 hover:bg-teal-50"><BadgeIndianRupee className="h-4 w-4" />{t('hpay.payNow')}</button>}
            {open && <button type="button" disabled={pdf.busy} onClick={() => download(open.id)} className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-white/15 px-3.5 text-sm font-semibold text-white hover:bg-white/25"><Download className="h-4 w-4" />{t('hsub.download')}</button>}
            {canChange && self && plan.pricePaise != null && <button type="button" onClick={() => setTarget({ offer: self, cycle: other })} className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-white/15 px-3.5 text-sm font-semibold text-white hover:bg-white/25"><Repeat className="h-4 w-4" />{t('planChange.switchCycle', { cycle: t(`planChange.cycle.${other}`) })}</button>}
            <span className="flex-1" />
            <span className="inline-flex items-center gap-1.5 text-xs text-teal-100"><Bell className="h-3.5 w-3.5" />{t('hsub.reminders')}</span>
          </div>
        </section>
        <section className={`${CARD} p-6`}>
          <h3 className="font-semibold text-slate-900 dark:text-white">{t('hsub.usage')}</h3><p className="mb-5 text-xs text-slate-500 dark:text-slate-400">{t('hsub.limitsOf', { plan: plan.name })}</p>
          <div className="space-y-4">
            {meter(KeyRound, t('hsub.logins'), data.usage.logins, plan.limits.users)}
            {meter(GitBranch, t('hsub.branches'), data.usage.branches, plan.limits.branches)}
          </div>
        </section>
      </div>

      {data.offers.length > 0 && <PlanCards offers={data.offers} current={plan} canChange={canChange} onChoose={setTarget} />}

      <section className={CARD}>
        <CardHead title={t('hsub.invoices')} sub={<>{t('hsub.invoicesText', { name: data.legalName })} <span className="font-mono">{data.gstin || '—'}</span></>} />
        <Table
          rows={data.invoices} rowKey={(i) => i.id} minWidth="760px" empty={t('hsub.noInvoices')} rowClass={() => 'hover:bg-slate-50 dark:hover:bg-slate-800/40'}
          columns={[
            { head: t('hsub.col.invoice'), cell: (i) => <span className="font-mono text-[13px] font-semibold">{i.number}</span> },
            { head: t('hsub.col.date'), cell: (i) => fmtDate(i.issuedAt) },
            { head: t('hsub.col.period'), cell: (i) => `${fmtDate(i.periodStart)} – ${fmtDate(i.periodEnd)}` },
            { head: t('hsub.col.plan'), cell: (i) => (i.kind === 'upgrade' ? t('hsub.upgradeInvoice') : plan.name) },
            { head: t('hsub.col.amount'), right: true, cell: (i) => <><span className="font-semibold tabular-nums">{inr(i.totalPaise)}</span><span className="block text-[11px] text-slate-400">{t('hsub.gstOf', { gst: inr(i.taxPaise) })}</span></> },
            { head: t('hsub.col.status'), className: 'pr-5', cell: (i) => (
              <div className="flex items-center justify-end gap-2">
                {i.status === 'paid' ? <Badge tone="emerald" icon={CircleCheck}>{t('hsub.paid')}</Badge> : <Badge tone="amber" icon={Hourglass}>{t(i.status === 'partially_paid' ? 'hsub.partlyPaid' : 'hsub.unpaid')}</Badge>}
                <IconButton icon={Download} label={t('hsub.downloadOne', { number: i.number })} disabled={pdf.busy} onClick={() => download(i.id)} />
              </div>
            ) },
          ]}
        />
      </section>

      <section className={CARD}>
        <CardHead title={t('hpay.payments')} sub={data.creditPaise > 0 ? t('hpay.credit', { amount: inr(data.creditPaise) }) : t('hpay.paymentsText')} />
        <Table
          rows={data.payments} rowKey={(p) => p.id} minWidth="720px" empty={t('hpay.noPayments')}
          columns={[
            { head: t('hpay.col.payment'), cell: (p) => <><span className="font-mono text-[13px] font-semibold">{p.number}</span><span className="block text-[11px] text-slate-400">{p.invoiceNumber}</span></> },
            { head: t('hpay.col.utr'), cell: (p) => <span className="font-mono text-[13px]">{p.utr || '—'}</span> },
            { head: t('hpay.col.paidOn'), cell: (p) => fmtDate(p.paidOn) },
            { head: t('hpay.col.amount'), right: true, cell: (p) => <span className="font-semibold tabular-nums">{inr(p.receivedPaise ?? p.amountPaise)}</span> },
            { head: t('hpay.col.status'), className: 'pr-5', cell: (p) => (
              <div className="flex items-center justify-end gap-2">
                <span className="text-right"><Badge tone={PAY_TONE[p.status]}>{t(`hpay.status.${p.status}`)}</Badge>{p.rejectReason && <span className="mt-0.5 block text-[11px] text-rose-500">{p.rejectReason}</span>}</span>
                {p.receiptNumber && <IconButton icon={Download} label={t('hpay.receipt', { number: p.receiptNumber })} disabled={pdf.busy} onClick={() => receipt(p.id)} />}
              </div>
            ) },
          ]}
        />
      </section>
    </div>
  )
}

const PAY_TONE = { pending: 'amber', approval: 'amber', verified: 'emerald', partial: 'violet', rejected: 'rose' } as const

/** Shown once the renewal date has passed (demo: renewPanel). */
function RenewPanel({ sub: s, invoice, onPay }: { sub: Subscription; invoice?: Invoice; onPay: () => void }) {
  const { t } = useTranslation()
  if (s.status !== 'grace' && s.status !== 'expired' && s.status !== 'archived') return null
  const grace = s.status === 'grace'
  return (
    <section className="overflow-hidden rounded-2xl border border-rose-200 bg-white shadow-card dark:border-rose-500/30 dark:bg-slate-900">
      <div className="flex flex-wrap items-center gap-4 bg-rose-50 px-5 py-4 dark:bg-rose-500/10">
        <span className="grid h-11 w-11 place-items-center rounded-xl bg-rose-100 text-rose-600 dark:bg-rose-500/15"><CalendarX className="h-5 w-5" /></span>
        <div className="min-w-0 flex-1">
          <p className="font-semibold text-rose-800 dark:text-rose-200">{t(grace ? 'hsub.graceTitle' : 'hsub.endedTitle', { date: fmtDate(grace ? s.graceEndsAt : s.renewsAt) })}</p>
          <p className="text-sm text-rose-700/80 dark:text-rose-300/80">{t(grace ? 'hsub.graceText' : 'hsub.endedText')}</p>
        </div>
        {invoice && <Button kind="danger" icon={BadgeIndianRupee} size="h-10 px-4" onClick={onPay}>{t('hsub.renewPay', { amount: inr(invoice.totalPaise - invoice.paidPaise) })}</Button>}
      </div>
    </section>
  )
}
