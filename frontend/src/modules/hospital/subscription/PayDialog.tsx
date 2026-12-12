import { useQuery, useQueryClient } from '@tanstack/react-query'
import { BadgeIndianRupee, CircleX, Landmark, Send } from 'lucide-react'
import { useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { cleanUTR, inr, rupeesOf, toPaise, today } from '../../../lib/money.ts'
import { ApiError } from '../../../lib/api.ts'
import { Note } from '../../../ui/display.tsx'
import { Field, Select } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { Failed, Loading } from '../../../ui/states.tsx'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'

type Account = { id: string; kind: 'bank' | 'upi'; label: string; masked: string; holder: string; bank?: string; number?: string; ifsc?: string; branch?: string; vpa?: string; isDefault: boolean; qr?: string }
type Open = { id: string; number: string; totalPaise: number; paidPaise: number }
type PayTo = { invoices: Open[]; accounts: Account[]; payee: string; creditPaise: number }

const MAX_FILE = 5 << 20

/** Demo: openRenew. Pay HMS by bank or UPI, then send the UTR and, if wanted, a screenshot. */
export function PayDialog({ plan, invoiceId, onClose }: { plan: string; invoiceId?: string; onClose: () => void }) {
  const { t } = useTranslation()
  const { data, isError, refetch } = useQuery({ queryKey: ['subscription', 'pay'], queryFn: () => hospital.get<PayTo>('/subscription/pay') })
  const inv = data?.invoices.find((i) => i.id === invoiceId) ?? data?.invoices[0]
  const body = !data ? (isError ? <Failed onRetry={() => void refetch()} /> : <Loading />)
    : !inv ? <Note tone="sky" icon={BadgeIndianRupee}>{t('hpay.noInvoice')}</Note>
      : !data.accounts.length ? <Note tone="amber" icon={Landmark}>{t('hpay.noAccounts')}</Note> : null
  if (body || !data || !inv) {
    return <Modal title={t('hpay.pay')} icon={BadgeIndianRupee} size="max-w-2xl" onClose={onClose}>{body}</Modal>
  }
  return <Form data={data} inv={inv} plan={plan} onClose={onClose} />
}

function Form({ data, inv, plan, onClose }: { data: PayTo; inv: Open; plan: string; onClose: () => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const submit = useSubmit()
  const due = inv.totalPaise - inv.paidPaise
  const bank = data.accounts.find((a) => a.kind === 'bank')
  const upi = data.accounts.find((a) => a.kind === 'upi')
  const [utr, setUtr] = useState('')
  const [amount, setAmount] = useState(rupeesOf(due))
  const [date, setDate] = useState(today)
  const [into, setInto] = useState((data.accounts.find((a) => a.isDefault) ?? data.accounts[0]).id)
  const [file, setFile] = useState<File | null>(null)
  const label = t('hpay.label', { plan, number: inv.number })

  const send = () => {
    const paise = toPaise(amount)
    const bad: Record<string, string> = {}
    if (!/^[A-Z0-9]{10,22}$/.test(cleanUTR(utr))) bad.utr = t('pay.utr10')
    if (!(paise > 0)) bad.amountPaise = t('pay.amountNeeded')
    if (!date) bad.paidOn = t('common.required')
    if (file && file.size > MAX_FILE) bad.file = t('hpay.tooBig')
    if (Object.keys(bad).length) return submit.fail(bad)
    void submit.run(async () => {
      const { payment } = await hospital.post<{ payment: { id: string } }>('/subscription/payments', { invoiceId: inv.id, utr: cleanUTR(utr), amountPaise: paise, paidOn: date, accountId: into })
      let proofError = ''
      if (file) {
        try {
          await hospital.put(`/subscription/payments/${payment.id}/proof`, file)
        } catch (e) {
          proofError = e instanceof ApiError ? (e.fields.file || e.message) : t('common.serverError')
        }
      }
      void queries.invalidateQueries({ queryKey: ['subscription'] })
      if (proofError) toast(t('hpay.sent'), t('hpay.proofFailed', { why: proofError }), 'amber', Send)
      else toast(t('hpay.sent'), t('hpay.sentText'), 'teal', Send)
      onClose()
    })
  }

  return (
    <Modal title={t('hpay.pay')} icon={BadgeIndianRupee} size="max-w-2xl" ok={t('hpay.submit')} submit={submit} onSubmit={send} onClose={onClose}
      sub={<Trans i18nKey="hpay.paySub" values={{ label, amount: inr(due) }} components={{ b: <b /> }} />}>
      <div className="grid gap-5 md:grid-cols-2">
        <div>
          <p className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('hpay.step1', { payee: data.payee || 'HMS' })}</p>
          {bank && (
            <div className="rounded-xl border border-slate-200 p-3 text-sm dark:border-slate-700">
              <p className="mb-2 flex items-center gap-2 font-semibold"><Landmark className="h-4 w-4 text-sky-600" />{t('hpay.bankTitle')}</p>
              {([[t('hpay.name'), bank.holder], [t('hpay.bank'), bank.bank], [t('hpay.account'), bank.number], [t('hpay.ifsc'), bank.ifsc]] as const).map(([k, v]) => (
                <p key={k} className="flex justify-between gap-2 py-0.5"><span className="text-slate-500">{k}</span><span className="text-right font-mono text-[13px]">{v}</span></p>
              ))}
            </div>
          )}
          {upi && (
            <div className="mt-3 flex items-center gap-3 rounded-xl border border-slate-200 p-3 text-sm dark:border-slate-700">
              {upi.qr && <div className="rounded-lg bg-white p-1"><img src={upi.qr} alt={t('hpay.upi')} className="h-24 w-24" /></div>}
              <div><p className="font-semibold">{t('hpay.upi')}</p><p className="font-mono text-[13px]">{upi.vpa}</p><p className="mt-1 text-xs text-slate-500">{t('hpay.scan')}</p></div>
            </div>
          )}
          <p className="mt-2 text-[11px] text-slate-500">{t('hpay.only')}</p>
          {data.creditPaise > 0 && <p className="mt-2 text-[11px] text-emerald-600">{t('hpay.credit', { amount: inr(data.creditPaise) })}</p>}
        </div>
        <div>
          <p className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-500">{t('hpay.step2')}</p>
          <div className="grid gap-3">
            <Field label={t('hpay.utr')} required mono maxLength={30} placeholder={t('hpay.utrHint')} value={utr} onChange={(e) => setUtr(e.target.value)} error={submit.fields.utr} />
            <div className="grid grid-cols-2 gap-3">
              <Field label={t('hpay.amount')} required inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} error={submit.fields.amountPaise} />
              <Field label={t('hpay.paidOn')} required type="date" max={today()} value={date} onChange={(e) => setDate(e.target.value)} error={submit.fields.paidOn} />
            </div>
            <Select label={t('hpay.into')} value={into} onChange={(e) => setInto(e.target.value)} error={submit.fields.accountId} options={data.accounts.map((a): [string, string] => [a.id, a.masked])} />
            <label className="block">
              <span className="mb-1.5 block text-[13px] font-medium text-slate-700 dark:text-slate-300">{t('hpay.file')}</span>
              <input type="file" accept="image/png,image/jpeg,application/pdf" onChange={(e) => setFile(e.target.files?.[0] ?? null)}
                className="block w-full text-sm text-slate-500 file:mr-3 file:rounded-lg file:border-0 file:bg-teal-50 file:px-3 file:py-2 file:text-sm file:font-semibold file:text-teal-700 dark:file:bg-teal-500/10 dark:file:text-teal-300" />
              <span className="mt-1 block text-[11px] text-slate-500">{t('hpay.fileHint')}</span>
              {submit.fields.file && <span className="mt-1 block text-xs font-medium text-rose-600 dark:text-rose-400">{submit.fields.file}</span>}
            </label>
          </div>
        </div>
      </div>
      {submit.error && <div className="mt-3"><Note tone="rose" icon={CircleX}>{submit.error}</Note></div>}
    </Modal>
  )
}
