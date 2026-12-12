import { BadgeCheck, BadgeIndianRupee, CircleX, Download, FileSearch, Info, Landmark, Receipt, TriangleAlert, Upload, UserCheck, X } from 'lucide-react'
import { useId, useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { Button, IconButton } from '../../../ui/Button.tsx'
import { Badge, CardHead, Details, Note, Table, Tile } from '../../../ui/display.tsx'
import { Field, Segmented, Select, TextArea } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Page } from '../../../ui/Page.tsx'
import { Failed, Loading, NoAccess } from '../../../ui/states.tsx'
import { CARD, TONES } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { platform } from '../api.ts'
import { useCan } from '../session.ts'
import { openPDF } from './billing.ts'
import { PAY, cleanUTR, rupeesOf, toPaise, today, useAccounts, usePayments, useReloadPayments, type Account, type Approval, type Payment, type Queue } from './payments.ts'

const TABS = ['pending', 'verified', 'rejected', 'all'] as const
type TabKey = (typeof TABS)[number]
const inTab = (tab: TabKey, p: Payment) => tab === 'all' || p.status === tab || (tab === 'verified' && p.status === 'partial') || (tab === 'pending' && p.status === 'approval')

export default function PaymentsPage() {
  const { t } = useTranslation()
  const see = useCan('account:view')
  const navigate = useNavigate()
  return (
    <Page title={t('pay.title')} sub={t('pay.sub')} crumbs={[[t('shell.platform'), '/'], [t('pay.title')]]}
      actions={see && <Button icon={Landmark} onClick={() => void navigate('/accounts')}>{t('pay.accountsLink')}</Button>}>
      {see ? <Payments /> : <div className={CARD}><NoAccess /></div>}
    </Page>
  )
}

export function PayStatusBadge({ p }: { p: Payment }) {
  const { t } = useTranslation()
  const [tone, icon] = PAY[p.status]
  return <Badge tone={tone} icon={icon}>{t(`pay.status.${p.status}`)}</Badge>
}

function Payments() {
  const { t } = useTranslation()
  const { data, isError, refetch } = usePayments()
  const [tab, setTab] = useState<TabKey>('pending')
  if (!data) return <div className={CARD}>{isError ? <Failed onRetry={() => void refetch()} /> : <Loading />}</div>
  const n = (s: Payment['status']) => data.payments.filter((p) => p.status === s && p.source !== 'credit').length
  const limit = inr(data.approvalAbovePaise)
  const shown = data.payments.filter((p) => p.source !== 'credit' && inTab(tab, p))
  const checker = data.makerChecker
  return (
    <div className="space-y-5">
      {!checker.works && <Note tone="amber" icon={TriangleAlert}>{t('pay.checkerOff', { why: t(checker.wanted ? 'pay.checkerFew' : 'pay.checkerSwitched'), limit })}</Note>}
      {data.approvals.length > 0 && <Approvals queue={data} />}
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile icon={PAY.pending[1]} tone="amber" label={t('pay.tiles.pending')} value={n('pending')} />
        <Tile icon={UserCheck} tone="violet" label={t('pay.tiles.approval')} value={data.approvals.length} />
        <Tile icon={BadgeCheck} tone="emerald" label={t('pay.tiles.verified')} value={inr(data.verified30Paise)} />
        <Tile icon={X} tone="rose" label={t('pay.tiles.rejected')} value={n('rejected')} />
      </div>
      <section className={CARD}>
        <div className="flex flex-wrap items-center gap-2 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <Segmented label={t('pay.show')} value={tab} onChange={setTab} options={TABS.map((k) => [k, t(`pay.tabs.${k}`), k === 'all' ? undefined : k === 'verified' ? n('verified') + n('partial') : k === 'pending' ? n('pending') + n('approval') : n(k)])} />
        </div>
        <PayTable rows={shown} queue={data} />
      </section>
      <section className={`${CARD} p-5`}>
        <h3 className="font-semibold">{t('pay.flow')}</h3>
        <ol className="mt-4 grid gap-3 text-sm md:grid-cols-5">
          {(t('pay.steps', { returnObjects: true }) as [string, string][]).map(([a, b], k) => (
            <li key={a} className="rounded-xl bg-slate-50 p-3 dark:bg-slate-800/60"><span className="flex items-center gap-2 font-semibold"><span className="grid h-6 w-6 place-items-center rounded-full bg-teal-600 text-[11px] text-white">{k + 1}</span>{a}</span><p className="mt-1 text-xs text-slate-500">{b}</p></li>
          ))}
        </ol>
      </section>
    </div>
  )
}

function Approvals({ queue }: { queue: Queue }) {
  const { t } = useTranslation()
  const pay = useCan('payment:verify')
  const extend = useCan('subscription:extend')
  const reload = useReloadPayments()
  const work = useSubmit()
  const decide = (a: Approval, yes: boolean) => void work.run(async () => {
    await platform.post(`/approvals/${a.id}/${yes ? 'approve' : 'decline'}`)
    toast(t(yes ? 'pay.approved' : 'pay.declined'), a.tenantName, yes ? 'emerald' : 'rose', yes ? UserCheck : X)
    reload()
  }, (e) => { if (e.code === 'already_done') reload() })
  const label = (a: Approval) => a.kind === 'payment'
    ? t('pay.approvalPayment', { amount: inr(a.receivedPaise ?? 0), name: a.tenantName })
    : t('pay.approvalActivation', { name: a.tenantName, date: a.renewsAt ? fmtDate(a.renewsAt) : '' })
  return (
    <section className={`${CARD} border-violet-200 dark:border-violet-500/30`}>
      <CardHead title={t('pay.approvals')} sub={t('pay.approvalsText', { limit: inr(queue.approvalAbovePaise) })} />
      <ul className="divide-y divide-slate-100 dark:divide-slate-800">
        {queue.approvals.map((a) => {
          const self = a.requestedBy === queue.me
          const can = a.kind === 'payment' ? pay : extend
          return (
            <li key={a.id} className="flex flex-wrap items-center gap-3 px-5 py-3 text-sm">
              <span className={`grid h-8 w-8 place-items-center rounded-lg ${TONES.violet}`}><UserCheck className="h-4 w-4" /></span>
              <div className="min-w-0 flex-1"><p className="font-medium">{label(a)}</p><p className="text-xs text-slate-500">{t('pay.recordedBy', { name: a.requestedName })}{a.reason && ` · ${a.reason}`}</p></div>
              {self && <span className="text-xs text-slate-500"><Info className="inline h-3.5 w-3.5" /> {t('pay.switchMember')}</span>}
              {can && <Button icon={X} size="h-8 px-2.5" disabled={work.busy} onClick={() => decide(a, false)}>{t('pay.decline')}</Button>}
              <Button kind="primary" icon={BadgeCheck} size="h-8 px-3" disabled={self || !can || work.busy} onClick={() => decide(a, true)}>{t('pay.approve')}</Button>
            </li>
          )
        })}
      </ul>
      {work.error && <div className="px-5 pb-4"><Note tone="rose" icon={CircleX}>{work.error}</Note></div>}
    </section>
  )
}

/** Demo: payTable. Used by the Payments page and a hospital's Billing tab. */
export function PayTable({ rows, queue, tenantId }: { rows: Payment[]; queue?: Queue; tenantId?: string }) {
  const { t } = useTranslation()
  const pay = useCan('payment:verify')
  const [open, setOpen] = useState<{ kind: 'verify' | 'reject' | 'proof'; p: Payment } | null>(null)
  const work = useSubmit()
  const receipt = (p: Payment) => void work.run(() => openPDF(`/tenants/${p.tenantId}/payments/${p.id}/receipt`))
  return (
    <>
      <Table
        rows={rows} rowKey={(p) => p.id} minWidth="1060px" empty={t('pay.none')} rowClass={() => 'hover:bg-slate-50 dark:hover:bg-slate-800/40'}
        columns={[
          { head: t('pay.col.payment'), cell: (p) => <><span className="font-mono text-[13px] font-semibold">{p.number}</span><span className="block text-[11px] text-slate-400">{p.invoiceNumber}</span></> },
          ...(tenantId ? [] : [{ head: t('pay.col.tenant'), cell: (p: Payment) => <><Link to={`/tenants/${p.tenantId}/billing`} className="text-left font-medium hover:text-teal-700">{p.tenantName}</Link><span className="block text-[11px] text-slate-400">{p.byName}</span></> }]),
          { head: t('pay.col.utr'), cell: (p) => <><span className="font-mono text-[13px]">{p.utr || '—'}</span><span className="block text-[11px] text-slate-400">{t(`pay.method.${p.method}`)}{p.duplicate && <> · <b className="text-rose-500">{t('pay.duplicate')}</b></>}</span></> },
          { head: t('pay.col.paidOn'), cell: (p) => fmtDate(p.paidOn) },
          { head: t('pay.col.into'), cell: (p) => <span className="text-xs">{p.accountLabel || '—'}</span> },
          { head: t('pay.col.amount'), right: true, cell: (p) => <><span className="font-semibold tabular-nums">{inr(p.receivedPaise ?? p.amountPaise)}</span><span className="block text-[11px] text-slate-400">{t('pay.dueOf', { amount: inr(p.invoiceBalancePaise) })}</span></> },
          { head: t('pay.col.status'), cell: (p) => <><PayStatusBadge p={p} />{p.rejectReason && <span className="mt-0.5 block text-[11px] text-rose-500">{p.rejectReason}</span>}</> },
          { head: '', className: 'pr-4', cell: (p) => (
            <div className="flex justify-end gap-1">
              {p.source !== 'credit' && <IconButton icon={FileSearch} label={t('pay.viewProof')} onClick={() => setOpen({ kind: 'proof', p })} />}
              {p.receiptNumber && <IconButton icon={Download} label={t('pay.receipt', { number: p.receiptNumber })} disabled={work.busy} onClick={() => receipt(p)} />}
              {p.status === 'pending' && pay && <>
                <Button kind="soft" icon={BadgeCheck} size="h-8 px-2.5" onClick={() => setOpen({ kind: 'verify', p })}>{t('pay.verify')}</Button>
                <IconButton icon={X} label={t('pay.reject')} onClick={() => setOpen({ kind: 'reject', p })} />
              </>}
            </div>
          ) },
        ]}
      />
      {work.error && <div className="px-5 pb-4"><Note tone="rose" icon={CircleX}>{work.error}</Note></div>}
      {open?.kind === 'verify' && <VerifyDialog p={open.p} limit={queue?.approvalAbovePaise ?? 5_000_000} onClose={() => setOpen(null)} />}
      {open?.kind === 'reject' && <RejectDialog p={open.p} reasons={queue?.rejectReasons} onClose={() => setOpen(null)} />}
      {open?.kind === 'proof' && <ProofDialog p={open.p} onClose={() => setOpen(null)} />}
    </>
  )
}

function VerifyDialog({ p, limit, onClose }: { p: Payment; limit: number; onClose: () => void }) {
  const { t } = useTranslation()
  const id = useId()
  const submit = useSubmit()
  const reload = useReloadPayments()
  const accounts = useAccounts()
  const [amount, setAmount] = useState(rupeesOf(p.amountPaise))
  const [date, setDate] = useState(p.paidOn)
  const [account, setAccount] = useState(p.accountId ?? '')
  const [matched, setMatched] = useState(false)
  const active = (accounts.data ?? []).filter((a) => a.active || a.id === p.accountId)
  const send = () => {
    const paise = toPaise(amount)
    const bad: Record<string, string> = {}
    if (!(paise > 0)) bad.receivedPaise = t('pay.amountNeeded')
    if (!matched) bad.matched = t('pay.matched')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const { result } = await platform.post<{ result: 'paid' | 'partial' | 'approval' }>(`/payments/${p.id}/verify`, { receivedPaise: paise, creditedOn: date, accountId: account, matched })
      if (result === 'paid') toast(t('pay.paidDone'), t('pay.paidText', { name: p.tenantName ?? '' }), 'emerald', BadgeCheck)
      else if (result === 'partial') toast(t('pay.partialDone'), t('pay.partialText'), 'violet', PAY.partial[1])
      else toast(t('pay.approvalDone'), t('pay.approvalText', { limit: inr(limit) }), 'violet', UserCheck)
      reload()
      onClose()
    }, (e) => { if (e.code === 'already_done') reload() })
  }
  return (
    <Modal title={t('pay.verifyTitle')} icon={BadgeCheck} tone="emerald" size="max-w-md" ok={t('pay.verifyOk')} submit={submit} onSubmit={send} onClose={onClose}
      sub={<Trans i18nKey="pay.verifySub" values={{ name: p.tenantName ?? '', invoice: p.invoiceNumber, amount: inr(p.invoiceBalancePaise) }} />}>
      {p.duplicate && <div className="mb-3"><Note tone="rose" icon={TriangleAlert}>{t(p.duplicateVerified ? 'pay.dupVerified' : 'pay.dupOther')}</Note></div>}
      <div className="rounded-xl bg-slate-50 p-3 text-sm dark:bg-slate-800/60">
        <Details items={[[t('pay.col.utr'), <span key="u" className="font-mono">{p.utr}</span>], [t('pay.recordMethod'), t(`pay.method.${p.method}`)], [t('pay.claimed'), inr(p.amountPaise)], [t('pay.col.paidOn'), fmtDate(p.paidOn)]]} />
      </div>
      <div className="mt-4 grid gap-4 sm:grid-cols-2">
        <Field label={t('pay.received')} required inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} error={submit.fields.receivedPaise} />
        <Field label={t('pay.creditedOn')} type="date" required max={today()} value={date} onChange={(e) => setDate(e.target.value)} error={submit.fields.creditedOn} />
        <Select label={t('pay.receivedInto')} full value={account} onChange={(e) => setAccount(e.target.value)} error={submit.fields.accountId}
          options={[['', '—'], ...active.map((a): [string, string] => [a.id, `${a.label} · ${a.masked}`])]} />
      </div>
      <label className="mt-4 flex items-start gap-2 text-sm"><input type="checkbox" checked={matched} onChange={(e) => setMatched(e.target.checked)} aria-describedby={submit.fields.matched ? `${id}-m` : undefined} className="mt-0.5 h-4 w-4 rounded border-slate-300 text-teal-600" /> {t('pay.matched')}</label>
      {submit.fields.matched && <span id={`${id}-m`} className="text-xs font-medium text-rose-600">{submit.fields.matched}</span>}
      <p className="mt-3 text-xs text-slate-500"><Trans i18nKey="pay.verifyRule" values={{ limit: inr(limit) }} components={{ b: <b /> }} /></p>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

const REASONS = ['UTR not found in bank statement', 'Amount does not match', 'Paid into a wrong / old account', 'Screenshot unclear — send bank statement', 'Other']

function RejectDialog({ p, reasons = REASONS, onClose }: { p: Payment; reasons?: string[]; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPayments()
  const [reason, setReason] = useState(reasons[0])
  const [note, setNote] = useState('')
  const send = () => void submit.run(async () => {
    await platform.post(`/payments/${p.id}/reject`, { reason, note })
    toast(t('pay.rejected'), t('pay.rejectedText'), 'rose', X)
    reload()
    onClose()
  }, (e) => { if (e.code === 'already_done') reload() })
  return (
    <Modal title={t('pay.rejectTitle')} icon={X} tone="rose" size="max-w-md" danger ok={t('pay.rejectOk')} submit={submit} onSubmit={send} onClose={onClose}
      sub={t('pay.rejectSub', { name: p.tenantName ?? '', amount: inr(p.amountPaise), utr: p.utr })}>
      <Select label={t('pay.rejectReason')} value={reason} onChange={(e) => setReason(e.target.value)} error={submit.fields.reason} options={reasons.map((r): [string, string] => [r, r])} />
      <div className="mt-4"><TextArea label={t('pay.rejectNote')} rows={2} maxLength={200} value={note} onChange={(e) => setNote(e.target.value)} error={submit.fields.note} /></div>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

function ProofDialog({ p, onClose }: { p: Payment; onClose: () => void }) {
  const { t } = useTranslation()
  const work = useSubmit()
  const open = () => void work.run(() => openPDF(`/payments/${p.id}/proof`))
  return (
    <Modal title={t('pay.proofTitle')} icon={FileSearch} size="max-w-md" sub={t('pay.proofSub', { name: p.byName, date: fmtDate(p.submittedAt) })} onClose={onClose}
      foot={<Button onClick={onClose}>{t('pay.close')}</Button>}>
      <div className="rounded-2xl border border-slate-200 bg-gradient-to-b from-slate-50 to-white p-5 font-mono text-[13px] dark:border-slate-700 dark:from-slate-800 dark:to-slate-900">
        <p className="text-center text-2xl font-bold text-emerald-600">{inr(p.amountPaise)}</p>
        <div className="mt-4 space-y-1.5">
          {([[t('pay.col.utr'), p.utr], [t('pay.col.paidOn'), fmtDate(p.paidOn)], [t('pay.col.tenant'), p.tenantName ?? ''], [t('pay.col.into'), p.accountLabel || '—'], [t('pay.recordInvoice'), p.invoiceNumber]] as const).map(([k, v]) => (
            <p key={k} className="flex justify-between gap-3"><span className="text-slate-400">{k}</span><span className="text-right">{v}</span></p>
          ))}
        </div>
      </div>
      <div className="mt-3">
        {p.hasProof ? <Button kind="primary" icon={FileSearch} size="h-9 px-3 w-full" disabled={work.busy} onClick={open}>{t('pay.proofOpen')}</Button>
          : <Note tone="amber" icon={Upload}>{t('pay.noProof')}</Note>}
      </div>
      {work.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{work.error}</Note></div>}
    </Modal>
  )
}

const METHODS = ['neft', 'imps', 'rtgs', 'upi', 'cheque'] as const

/** Demo: recordPayment. A payment the hospital didn't upload, put in the queue to verify. */
export function RecordDialog({ tenant, invoice, onClose }: { tenant: { id: string; name: string }; invoice: { id: string; number: string; balancePaise: number }; onClose: () => void }) {
  const { t } = useTranslation()
  const submit = useSubmit()
  const reload = useReloadPayments()
  const accounts = useAccounts()
  const active = (accounts.data ?? []).filter((a: Account) => a.active)
  const [utr, setUtr] = useState('')
  const [method, setMethod] = useState<(typeof METHODS)[number]>('neft')
  const [amount, setAmount] = useState(rupeesOf(invoice.balancePaise))
  const [date, setDate] = useState(today)
  const [account, setAccount] = useState('')
  const into = account || active.find((a) => a.isDefault)?.id || active[0]?.id || ''
  const send = () => {
    const paise = toPaise(amount)
    const bad: Record<string, string> = {}
    if (!/^[A-Z0-9]{6,22}$/.test(cleanUTR(utr))) bad.utr = t('pay.utr6')
    if (!(paise > 0)) bad.amountPaise = t('pay.amountNeeded')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      await platform.post(`/tenants/${tenant.id}/payments`, { invoiceId: invoice.id, utr: cleanUTR(utr), method, amountPaise: paise, paidOn: date, accountId: into })
      toast(t('pay.recorded'), t('pay.recordedText'), 'teal', BadgeIndianRupee)
      reload()
      onClose()
    })
  }
  return (
    <Modal title={t('pay.recordTitle')} icon={BadgeIndianRupee} size="max-w-md" sub={t('pay.recordSub', { name: tenant.name })} ok={t('pay.recordOk')} submit={submit} onSubmit={send} onClose={onClose}>
      {!active.length && accounts.data ? <Note tone="amber" icon={Landmark}>{t('pay.noAccounts')}</Note> : (
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('pay.recordUtr')} required mono maxLength={30} value={utr} onChange={(e) => setUtr(e.target.value)} error={submit.fields.utr} />
          <Select label={t('pay.recordMethod')} value={method} onChange={(e) => setMethod(e.target.value as typeof method)} error={submit.fields.method} options={METHODS.map((m): [string, string] => [m, t(`pay.method.${m}`)])} />
          <Field label={t('pay.recordAmount')} required inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} error={submit.fields.amountPaise} />
          <Field label={t('pay.recordDate')} type="date" required max={today()} value={date} onChange={(e) => setDate(e.target.value)} error={submit.fields.paidOn} />
          <Select label={t('pay.recordInto')} full value={into} onChange={(e) => setAccount(e.target.value)} error={submit.fields.accountId} options={active.map((a): [string, string] => [a.id, `${a.label} · ${a.masked}`])} />
          <p className="text-xs text-slate-500 sm:col-span-2"><Receipt className="inline h-3.5 w-3.5" /> {t('pay.recordInvoice')}: <span className="font-mono">{invoice.number}</span></p>
        </div>
      )}
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}

