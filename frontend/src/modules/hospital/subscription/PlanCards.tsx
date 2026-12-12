import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDownRight, ArrowUpRight, Check, CircleCheck, CircleX, Gem, Phone, Repeat } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from '../../../lib/api.ts'
import { fmtDate } from '../../../lib/date.ts'
import { inr } from '../../../lib/money.ts'
import { Button } from '../../../ui/Button.tsx'
import { CardHead, Note } from '../../../ui/display.tsx'
import { Segmented } from '../../../ui/form.tsx'
import { Modal } from '../../../ui/Modal.tsx'
import { QuoteBox, type Quote } from '../../../ui/QuoteBox.tsx'
import { Loading } from '../../../ui/states.tsx'
import { CARD } from '../../../ui/styles.ts'
import { toast } from '../../../ui/toast.ts'
import { useSubmit } from '../../../ui/useSubmit.ts'
import { hospital } from '../api.ts'
import { useSession, type Me } from '../session.ts'

export type Cycle = 'monthly' | 'yearly'
export type Offer = {
  planId: string; versionId: string; name: string; version: number; popular: boolean
  priceMonth: number | null; priceYear: number | null
  limits: { branches: number | null; users: number | null; storageGb: number | null }
  modules: string[]
}
export type Current = { planId: string; versionId: string; name: string; cycle: Cycle; pricePaise: number | null }
export type Target = { offer: Offer; cycle: Cycle }

const priceOf = (o: Offer, c: Cycle) => (c === 'monthly' ? o.priceMonth : o.priceYear)

/** Demo: renderSubscription's Plans card. A plan with a custom price is moved by HMS. */
export function PlanCards({ offers, current, canChange, onChoose }: { offers: Offer[]; current: Current; canChange: boolean; onChoose: (t: Target) => void }) {
  const { t } = useTranslation()
  const [cyc, setCyc] = useState<Cycle>(current.cycle)
  const now = offers.find((o) => o.planId === current.planId)
  const nowYear = now?.priceYear ?? 0
  return (
    <section className={CARD}>
      <CardHead title={t('planChange.plans')} sub={t('planChange.plansText')}
        right={<Segmented label={t('planChange.cycleLabel')} value={cyc} onChange={setCyc} options={[['monthly', t('planChange.monthly')], ['yearly', t('planChange.yearlySave')]]} />} />
      <div className="grid gap-4 p-5 md:grid-cols-3">
        {offers.map((o) => {
          const cur = o.planId === current.planId
          const pr = priceOf(o, cyc)
          const custom = pr == null
          const up = !custom && (o.priceYear ?? 0) > nowYear
          const feats = [
            o.limits.branches == null ? t('planChange.limit.anyBranches') : t('planChange.limit.branches', { n: o.limits.branches }),
            o.limits.users == null ? t('planChange.limit.anyUsers') : t('planChange.limit.users', { n: o.limits.users }),
            o.limits.storageGb == null ? t('planChange.limit.anyStorage') : t('planChange.limit.storage', { n: o.limits.storageGb }),
            t('planChange.limit.modules', { n: o.modules.length }),
          ]
          return (
            <article key={o.planId} className={`relative flex flex-col rounded-2xl border p-5 transition ${cur ? 'border-teal-500 ring-4 ring-teal-500/10' : 'border-slate-200 hover:-translate-y-0.5 hover:shadow-md dark:border-slate-700'}`}>
              {o.popular && <span className="absolute -top-2.5 right-4 rounded-full bg-amber-400 px-2 py-0.5 text-[10px] font-bold uppercase tracking-wider text-amber-950">{t('planChange.popular')}</span>}
              <div className="flex items-center gap-3"><span className="grid h-10 w-10 place-items-center rounded-xl bg-teal-50 text-teal-600 dark:bg-teal-500/10 dark:text-teal-400"><Gem className="h-5 w-5" /></span>
                <div><p className="font-semibold text-slate-900 dark:text-white">{o.name}</p><p className="text-xs text-slate-500 dark:text-slate-400">v{o.version}</p></div></div>
              <p className="mt-4"><span className="text-3xl font-bold tabular-nums text-slate-900 dark:text-white">{custom ? t('planChange.custom') : inr(pr)}</span>{!custom && <span className="text-sm text-slate-500"> / {t(`planChange.per.${cyc}`)}</span>}</p>
              <p className="text-[11px] text-slate-400">{custom ? t('planChange.customText') : cyc === 'yearly' ? t('planChange.effective', { price: inr(Math.round(pr / 12)) }) : t('planChange.plusGst')}</p>
              <ul className="mt-4 flex-1 space-y-2">{feats.map((f) => <li key={f} className="flex gap-2 text-[13px] text-slate-600 dark:text-slate-300"><Check className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />{f}</li>)}</ul>
              <div className="mt-5">
                {cur && cyc === current.cycle ? <Button icon={CircleCheck} size="h-10 px-4 w-full opacity-70" disabled>{t('planChange.currentPlan')}</Button>
                  : custom || current.pricePaise == null ? <Button icon={Phone} size="h-10 px-4 w-full" disabled>{t('planChange.askHms')}</Button>
                    : <Button kind={up ? 'primary' : 'ghost'} icon={cur ? Repeat : up ? ArrowUpRight : ArrowDownRight} size="h-10 px-4 w-full" disabled={!canChange} onClick={() => onChoose({ offer: o, cycle: cyc })}>
                      {cur ? t('planChange.switchTo', { cycle: t(`planChange.cycle.${cyc}`) }) : t(up ? 'planChange.upgrade' : 'planChange.downgrade')}
                    </Button>}
              </div>
            </article>
          )
        })}
      </div>
    </section>
  )
}

type Result = Quote & { applied: boolean; invoiceId?: string }

/** Demo: changePlan. Shows the server's quote; an upgrade goes on to the pay dialog for its invoice. */
export function ChangeDialog({ target, current, onClose, onPay }: { target: Target; current: Current; onClose: () => void; onPay: (invoiceId: string) => void }) {
  const { t } = useTranslation()
  const queries = useQueryClient()
  const { signIn } = useSession()
  const submit = useSubmit()
  const { offer, cycle } = target
  const quote = useQuery({
    queryKey: ['subscription', 'quote', offer.planId, cycle],
    queryFn: () => hospital.get<Quote>(`/subscription/plan-change?planId=${offer.planId}&cycle=${cycle}`), retry: false,
  })
  const q = quote.data
  const same = offer.planId === current.planId
  const title = same ? 'planChange.cycleTitle' : q?.kind === 'upgrade' ? 'planChange.upgradeTitle' : 'planChange.downgradeTitle'
  const send = () => void submit.run(async () => {
    const res = await hospital.post<Result>('/subscription/plan-change', { planId: offer.planId, cycle })
    void queries.invalidateQueries({ queryKey: ['subscription'] })
    if (res.applied) {
      toast(t('planChange.applied'), offer.name, 'teal', Repeat)
      void hospital.get<Me>('/auth/me').then(signIn, () => {})
      onClose()
    } else if (res.invoiceId) {
      onPay(res.invoiceId)
    } else {
      toast(t('planChange.scheduled'), t('planChange.scheduledText', { plan: offer.name, date: fmtDate(res.appliesAt!) }), 'teal', Repeat)
      onClose()
    }
  })
  const problem = submit.error || (quote.error instanceof ApiError ? quote.error.message : quote.error ? t('common.serverError') : '')
  return (
    <Modal title={t(title)} icon={q?.kind === 'upgrade' ? ArrowUpRight : Repeat} size="max-w-md" onClose={onClose} submit={submit} onSubmit={q ? send : undefined}
      sub={t('planChange.sub', { from: current.name, fromCycle: t(`planChange.cycle.${current.cycle}`), to: offer.name, toCycle: t(`planChange.cycle.${cycle}`) })}
      ok={q?.kind === 'upgrade' ? t('planChange.payAnd', { amount: inr(q.totalPaise) }) : t('planChange.confirm')}>
      {q ? <QuoteBox quote={q} /> : !quote.error && <Loading />}
      {problem && <div className="mt-3"><Note tone="rose" icon={CircleX}>{problem}</Note></div>}
    </Modal>
  )
}
