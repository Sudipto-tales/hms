import { Archive, BadgeIndianRupee, CalendarX, Download, FilePlus2, History, Hourglass, Repeat, Send } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, CardHead, Details, Note, Table } from '../../../ui/display.tsx'
import { Switch } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { PendingChange } from '../../../ui/QuoteBox.tsx'
import { Empty, Failed, Loading } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { ApiError } from '../../../lib/api.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'
import { isOn, openPDF, useReloadBilling, useSubscription, type Invoice, useDaysLabel } from './billing.ts'
import { SubBadge } from './parts.tsx'
import { SwitchDialog } from './SwitchDialog.tsx'
import { PayTable, RecordDialog } from './PaymentsPage.tsx'

const fmtTime = (iso: string) => new Date(iso).toLocaleString('en-IN', { day: 'numeric', month: 'short', year: 'numeric', hour: 'numeric', minute: '2-digit' })

export function InvoiceBadge({ status }: { status: Invoice['status'] }) {
  const { t } = useTranslation()
  const tone = ({ issued: 'amber', partially_paid: 'violet', paid: 'emerald', cancelled: 'slate' } as const)[status]
  return <Badge tone={tone}>{t(`subs.invoiceStatus.${status}`)}</Badge>
}

/** The hospital page's "Subscription & payments" tab (demo: tenant billing). */
export function TenantBilling({ tenant }: { tenant: { id: string; name: string } }) {
  const { t } = useTranslation()
  const days = useDaysLabel()
  const manage = useCan('subscription:manage')
  const extend = useCan('subscription:extend')
  const archive = useCan('tenant:manage')
  const reload = useReloadBilling()
  const work = useSubmit()
  const { data, error, refetch } = useSubscription(tenant.id)
  const pay = useCan('payment:verify')
  const seePayments = useCan('account:view')
  const [open, setOpen] = useState<'switch' | 'archive' | 'record' | null>(null)

  if (!data) {
    if (error instanceof ApiError && error.code === 'no_subscription') return <div className={CARD}><Empty icon={CalendarX} title={t('subs.noSub')} text={t('subs.noSubText')} /></div>
    return <div className={CARD}>{error ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
  }
  const s = data.subscription
  const open1 = data.invoices.find((i) => i.status === 'issued' || i.status === 'partially_paid')
  const on = isOn(s.status)
  const issue = () => void work.run(async () => {
    const { invoice } = await platform.post<{ invoice: Invoice }>(`/tenants/${tenant.id}/invoices`)
    toast(t('subs.issued'), invoice.number, 'teal', FilePlus2)
    reload()
  })
  const remind = () => void work.run(async () => {
    await platform.post(`/tenants/${tenant.id}/subscription/remind`)
    toast(t('subs.reminded'), tenant.name, 'teal', Send)
  })
  const pdf = (i: Invoice) => void work.run(() => openPDF(`/tenants/${tenant.id}/invoices/${i.id}/pdf`))
  const cancelChange = () => void work.run(async () => {
    await platform.del(`/tenants/${tenant.id}/plan-change`)
    toast(t('planChange.cancelled'), tenant.name, 'teal', Repeat)
    reload()
  })

  return (
    <div className="grid gap-5 xl:grid-cols-3">
      <section className={`${CARD} p-5`}>
        <div className="flex items-center justify-between"><h3 className="font-semibold">{t('subs.subscription')}</h3><SubBadge status={s.status} /></div>
        <div className="mt-4">
          <Details items={[
            [t('subs.col.plan'), data.plan ? `${data.plan.name} · v${data.plan.version}` : '—'],
            [t('subs.col.cycle'), data.plan ? t(`subs.cycle.${data.plan.cycle}`) : '—'],
            [t('subs.col.due'), open1 ? <>{inr(open1.totalPaise - open1.paidPaise)} <span className="text-xs font-normal text-slate-400">{t('subs.inclGst')}</span></> : '—'],
            [s.daysLeft < 0 ? t('subs.ended') : t('subs.renews'), <>{fmtDate(s.renewsAt)} <span className="block text-[11px] font-normal text-slate-400">{days(s)}</span></>],
          ]} />
        </div>
        {data.change && <div className="mt-4"><PendingChange change={data.change} busy={work.busy} onCancel={archive ? cancelChange : undefined} /></div>}
        {!on && <div className="mt-4"><Note tone="rose" icon={CalendarX}>{t('subs.expiredNote')}</Note></div>}
        {s.status === 'grace' && <div className="mt-4"><Note tone="amber" icon={Hourglass}>{t('subs.graceNote', { date: fmtDate(s.graceEndsAt) })}</Note></div>}
        <div className="mt-4 flex items-center justify-between rounded-xl border border-slate-200 p-3 dark:border-slate-700">
          <span className="text-sm font-medium">{t('subs.activeSwitch')}</span>
          <Switch on={on} disabled={s.status === 'archived' || !(on ? manage : extend)} label={t('subs.switchLabel', { name: tenant.name })} onChange={() => setOpen('switch')} />
        </div>
        <div className="mt-3 grid gap-2">
          {pay && open1 && <Button kind="primary" icon={BadgeIndianRupee} size="h-9 px-3 w-full" onClick={() => setOpen('record')}>{t('pay.record')}</Button>}
          {manage && on && !open1 && <Button kind="primary" icon={FilePlus2} size="h-9 px-3 w-full" disabled={work.busy} onClick={issue}>{t('subs.issue')}</Button>}
          {manage && <Button icon={Send} size="h-9 px-3 w-full" disabled={work.busy} onClick={remind}>{t('subs.remind')}</Button>}
          {archive && data.canArchive && <Button icon={Archive} size="h-9 px-3 w-full" onClick={() => setOpen('archive')}>{t('subs.archive')}</Button>}
        </div>
        {data.creditPaise > 0 && <div className="mt-3"><Note tone="emerald" icon={BadgeIndianRupee}>{t('pay.credit')}: <b>{inr(data.creditPaise)}</b></Note></div>}
        {work.error && <div className="mt-3"><Note tone="rose" icon={CalendarX}>{work.error}</Note></div>}
      </section>
      <div className="space-y-5 xl:col-span-2">
        {seePayments && <section className={CARD}><CardHead title={t('pay.fromTenant')} sub={t('pay.fromTenantText')} /><PayTable rows={data.payments} tenantId={tenant.id} /></section>}
        <section className={CARD}>
          <CardHead title={t('subs.invoices')} sub={t('subs.invoicesText')} />
          <Table
            rows={data.invoices} rowKey={(i) => i.id} minWidth="680px" empty={t('subs.noInvoices')}
            columns={[
              { head: t('subs.inv.number'), cell: (i) => <span className="font-mono text-[13px] font-semibold">{i.number}</span> },
              { head: t('subs.inv.date'), cell: (i) => fmtDate(i.issuedAt) },
              { head: t('subs.inv.period'), cell: (i) => `${fmtDate(i.periodStart)} – ${fmtDate(i.periodEnd)}` },
              { head: t('subs.inv.amount'), right: true, cell: (i) => <><span className="font-semibold tabular-nums">{inr(i.totalPaise)}</span><span className="block text-[11px] text-slate-400">{t('subs.inclGstOf', { gst: inr(i.taxPaise) })}</span></> },
              { head: t('subs.col.status'), className: 'pr-5', cell: (i) => <div className="flex items-center justify-end gap-2"><InvoiceBadge status={i.status} /><IconButton icon={Download} label={t('subs.download', { number: i.number })} disabled={work.busy} onClick={() => pdf(i)} /></div> },
            ]}
          />
        </section>
        <section className={CARD}>
          <CardHead title={t('subs.history')} />
          <ol className="divide-y divide-slate-100 dark:divide-slate-800">
            {data.events.map((e) => (
              <li key={e.at + e.event} className="flex items-start gap-3 px-5 py-3 text-sm">
                <History className="mt-0.5 h-4 w-4 shrink-0 text-slate-400" />
                <span className="min-w-0 flex-1">
                  <span className="font-medium text-slate-900 dark:text-white">{t(`subs.events.${e.event}`, { defaultValue: e.event })}</span>
                  {e.reason && <span className="text-slate-500"> — {e.reason}</span>}
                  <span className="block text-xs text-slate-500">{e.byName} · {fmtTime(e.at)}</span>
                </span>
              </li>
            ))}
          </ol>
        </section>
      </div>
      {open === 'switch' && <SwitchDialog tenant={tenant} off={on} cycle={data.plan?.cycle ?? 'yearly'} onClose={() => { setOpen(null); void refetch() }} />}
      {open === 'archive' && <ArchiveDialog tenant={tenant} onClose={() => setOpen(null)} />}
      {open === 'record' && open1 && <RecordDialog tenant={tenant} invoice={{ id: open1.id, number: open1.number, balancePaise: open1.totalPaise - open1.paidPaise }} onClose={() => setOpen(null)} />}
    </div>
  )
}

function ArchiveDialog({ tenant, onClose }: { tenant: { id: string; name: string }; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadBilling()
  const send = () => void submit.run(async () => {
    await platform.post(`/tenants/${tenant.id}/subscription/archive`, { reason: t('subs.archiveReason') })
    toast(t('subs.archived'), tenant.name, 'slate', Archive)
    reload()
    onClose()
  })
  return (
    <Modal title={t('subs.archive')} icon={Archive} tone="slate" size="max-w-md" sub={<><b>{tenant.name}</b> — {t('subs.archiveText')}</>} ok={t('subs.archive')} submit={submit} onSubmit={send} onClose={onClose}>
      {submit.error ? <Note tone="rose" icon={CalendarX}>{submit.error}</Note> : <p className="text-sm text-slate-600 dark:text-slate-300">{t('subs.archiveSure')}</p>}
    </Modal>
  )
}
